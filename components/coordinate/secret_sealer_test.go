package coordinate

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appclient "miren.dev/runtime/api/app"
	coreutil "miren.dev/runtime/api/core"
	"miren.dev/runtime/api/core/core_v1alpha"
	"miren.dev/runtime/api/entityserver"
	"miren.dev/runtime/pkg/etcdtest"
	"miren.dev/runtime/pkg/secret"
	"miren.dev/runtime/pkg/workloadidentity"
)

func startSecretStore(t *testing.T) *SecretStore {
	t.Helper()
	client, prefix := etcdtest.TestEtcdClient(t)
	ctx := t.Context()
	log := slog.New(slog.DiscardHandler)
	dir := t.TempDir()

	issuer, err := workloadidentity.NewIssuer(workloadidentity.IssuerConfig{DataPath: dir, IssuerURL: "https://cluster.example"})
	require.NoError(t, err)
	foundation := NewFoundation(log, CoordinatorConfig{DataPath: dir, Address: "localhost:0", EtcdEndpoints: client.Endpoints(), Prefix: prefix, NoAuth: true, WorkloadIssuer: issuer})
	require.NoError(t, foundation.Start(ctx))
	secrets := NewSecretStore(foundation)
	require.NoError(t, secrets.Start(ctx))
	t.Cleanup(func() {
		secrets.Stop()
		_ = foundation.Stop(ctx)
	})
	ec := entityserver.NewClient(log, foundation.eac)
	// A secret's owner is a reference to its app, which always exists by the
	// time the app's config is written.
	for _, name := range []string{"shop", "other"} {
		_, _, err := appclient.EnsureApp(ctx, ec.EAC(), name, "")
		require.NoError(t, err)
	}
	return secrets
}

func sensitiveSpec(value string) *core_v1alpha.ConfigSpec {
	return &core_v1alpha.ConfigSpec{Variables: []core_v1alpha.ConfigSpecVariables{
		{Key: "DATABASE_PASSWORD", Value: value, Sensitive: true},
		{Key: "LOG_LEVEL", Value: "info"},
	}}
}

func TestSealerStoresSensitiveValuesAsOwnedSecrets(t *testing.T) {
	store := startSecretStore(t)
	ctx := t.Context()
	resolver := store.ConfigSecrets()

	spec := sensitiveSpec("hunter2")
	require.NoError(t, coreutil.PinSecrets(ctx, resolver, spec, "app/shop"))

	sealed := spec.Variables[0]
	assert.Equal(t, secret.ClusterBackendName, sealed.Backend)
	assert.True(t, sealed.Sensitive)
	path, version, err := secret.ParseRef(sealed.Value)
	require.NoError(t, err)
	assert.Equal(t, "shop/DATABASE_PASSWORD", path)
	assert.NotEmpty(t, version, "the sealed reference is pinned")
	assert.Equal(t, "info", spec.Variables[1].Value)

	val, err := store.Registry().ResolveRef(ctx, secret.ClusterBackendName, sealed.Value)
	require.NoError(t, err)
	assert.Equal(t, "hunter2", string(val.Bytes))
	assert.Equal(t, "app/shop", val.Owner)

	// The next version of the app re-seals the same value: no new secret
	// version, so the pin doesn't move.
	again := sensitiveSpec("hunter2")
	require.NoError(t, coreutil.PinSecrets(ctx, resolver, again, "app/shop"))
	assert.Equal(t, sealed.Value, again.Variables[0].Value)

	// Another app can't reference it.
	stolen := &core_v1alpha.ConfigSpec{Variables: []core_v1alpha.ConfigSpecVariables{
		{Key: "X", Value: sealed.Value, Backend: secret.ClusterBackendName, Sensitive: true},
	}}
	require.ErrorIs(t, coreutil.PinSecrets(ctx, resolver, stolen, "app/other"), secret.ErrOwnedByOtherApp)
}

func TestSealerRefusesAnOperatorsUnownedSecretAtThePath(t *testing.T) {
	store := startSecretStore(t)
	ctx := t.Context()

	backend, err := store.Registry().Writable(secret.ClusterBackendName)
	require.NoError(t, err)
	_, _, err = backend.Put(ctx, "shop/DATABASE_PASSWORD", []byte("shared"))
	require.NoError(t, err)

	err = coreutil.PinSecrets(ctx, store.ConfigSecrets(), sensitiveSpec("hunter2"), "app/shop")
	require.ErrorIs(t, err, secret.ErrNotOwned)
	assert.Contains(t, err.Error(), "DATABASE_PASSWORD")
	assert.Contains(t, err.Error(), "miren env set -e DATABASE_PASSWORD --ref shop/DATABASE_PASSWORD", "the error says how to clear the conflict")
}

// Each kind of variable is changed a different way, so the way out of a seal
// conflict has to name the right one. A bare `env set --ref` for a service
// variable would add an app-wide one and leave the conflict in place.
func TestRefAdviceMatchesTheVariableKind(t *testing.T) {
	assert.Contains(t, refAdvice("shop/KEY"), "`miren env set -e KEY --ref shop/KEY`")
	assert.Contains(t, refAdvice("shop/web/KEY"), "`miren env set -S web -e KEY --ref shop/web/KEY`")

	task := refAdvice("shop/tasks/migrate/KEY")
	assert.Contains(t, task, "task migrate's env in app.toml")
	assert.Contains(t, task, `"shop/tasks/migrate/KEY"`)
	assert.NotContains(t, task, "env set")

	// A service may be named "tasks"; its variables have one segment fewer.
	assert.Contains(t, refAdvice("shop/tasks/KEY"), "-S tasks -e KEY")

	// An encoded name is given back as the variable is actually called.
	assert.Contains(t, refAdvice(secret.SealPath("shop", "", "spring.datasource.password")),
		"`miren env set -e spring.datasource.password --ref shop/x-spring_2Edatasource_2Epassword`")
}

// An env var name only has to leave out "=", but a cluster secret path is far
// stricter. A name that isn't a valid path segment must still seal, or that one
// variable would block every write to its app.
func TestSealerStoresVariablesWhoseNamesArentPathSegments(t *testing.T) {
	store := startSecretStore(t)
	ctx := t.Context()

	spec := &core_v1alpha.ConfigSpec{
		Variables: []core_v1alpha.ConfigSpecVariables{
			{Key: "_API_TOKEN", Value: "underscore", Sensitive: true},
			{Key: "spring.datasource.password", Value: "dotted", Sensitive: true},
			{Key: "web/KEY", Value: "slashed", Sensitive: true},
		},
		Services: []core_v1alpha.ConfigSpecServices{{
			Name: "web",
			Env:  []core_v1alpha.ConfigSpecServicesEnv{{Key: "KEY", Value: "service", Sensitive: true}},
		}},
	}
	require.NoError(t, coreutil.PinSecrets(ctx, store.ConfigSecrets(), spec, "app/shop"))

	resolve := func(ref string) string {
		t.Helper()
		val, err := store.Registry().ResolveRef(ctx, secret.ClusterBackendName, ref)
		require.NoError(t, err)
		return string(val.Bytes)
	}
	for _, v := range spec.Variables {
		require.Equal(t, secret.ClusterBackendName, v.Backend, v.Key)
	}
	assert.Equal(t, "underscore", resolve(spec.Variables[0].Value))
	assert.Equal(t, "dotted", resolve(spec.Variables[1].Value))
	assert.Equal(t, "slashed", resolve(spec.Variables[2].Value))
	assert.Equal(t, "service", resolve(spec.Services[0].Env[0].Value),
		"an app-wide web/KEY and service web's KEY are separate secrets")
}
