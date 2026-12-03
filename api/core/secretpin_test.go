package compute

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"miren.dev/runtime/api/core/core_v1alpha"
	"miren.dev/runtime/pkg/secret"
)

// stubResolver resolves a floating reference to a fixed current version and
// honours an explicit pin, as every backend guarantees.
type stubResolver struct {
	current map[string]string
	calls   int
}

func (r *stubResolver) ResolveRef(ctx context.Context, backend, ref string) (secret.SecretValue, error) {
	r.calls++

	path, version, err := secret.ParseRef(ref)
	if err != nil {
		return secret.SecretValue{}, err
	}
	if version == "" {
		var ok bool
		version, ok = r.current[path]
		if !ok {
			return secret.SecretValue{}, secret.ErrNotFound
		}
	}
	return secret.SecretValue{Ref: secret.FormatRef(path, version), Bytes: []byte("value")}, nil
}

func TestSecretReferencesFindsSharedPerServiceAndPerTaskVariables(t *testing.T) {
	spec := &core_v1alpha.ConfigSpec{
		Variables: []core_v1alpha.ConfigSpecVariables{
			{Key: "PLAIN", Value: "10"},
			{Key: "STRIPE_API_KEY", Value: "payments/stripe-key", Backend: "cluster"},
		},
		Services: []core_v1alpha.ConfigSpecServices{
			{
				Name: "worker",
				Env: []core_v1alpha.ConfigSpecServicesEnv{
					{Key: "QUEUE", Value: "default"},
					{Key: "SIGNING_KEY", Value: "auth/signing", Backend: "prod-vault"},
				},
			},
		},
		Tasks: []core_v1alpha.ConfigSpecTasks{{
			Name: "migrate",
			Env: []core_v1alpha.ConfigSpecTasksEnv{
				{Key: "BATCH", Value: "50"},
				{Key: "DB_ADMIN", Value: "db/admin", Backend: "cluster"},
			},
		}},
	}

	refs := SecretReferences(spec)
	require.Len(t, refs, 3)

	assert.Equal(t, secret.Reference{Backend: "cluster", Ref: "payments/stripe-key", Key: "STRIPE_API_KEY"}, refs[0])
	assert.Equal(t, secret.Reference{Backend: "prod-vault", Ref: "auth/signing", Key: "SIGNING_KEY", Service: "worker"}, refs[1])
	assert.Equal(t, secret.Reference{Backend: "cluster", Ref: "db/admin", Key: "DB_ADMIN", Task: "migrate"}, refs[2])
}

func TestPinSecretsRewritesReferencesInPlace(t *testing.T) {
	r := &stubResolver{current: map[string]string{
		"payments/stripe-key": "x1A",
		"auth/signing":        "42",
		"db/admin":            "7",
	}}

	spec := &core_v1alpha.ConfigSpec{
		Variables: []core_v1alpha.ConfigSpecVariables{
			{Key: "PLAIN", Value: "10"},
			{Key: "STRIPE_API_KEY", Value: "payments/stripe-key", Backend: "cluster"},
		},
		Services: []core_v1alpha.ConfigSpecServices{{
			Name: "worker",
			Env: []core_v1alpha.ConfigSpecServicesEnv{
				{Key: "QUEUE", Value: "default"},
				{Key: "SIGNING_KEY", Value: "auth/signing", Backend: "prod-vault"},
			},
		}},
		Tasks: []core_v1alpha.ConfigSpecTasks{{
			Name: "migrate",
			Env: []core_v1alpha.ConfigSpecTasksEnv{
				{Key: "BATCH", Value: "50"},
				{Key: "DB_ADMIN", Value: "db/admin", Backend: "cluster"},
			},
		}},
	}

	require.NoError(t, PinSecrets(context.Background(), r, spec, ""))

	assert.Equal(t, "payments/stripe-key@x1A", spec.Variables[1].Value)
	assert.Equal(t, "auth/signing@42", spec.Services[0].Env[1].Value)
	assert.Equal(t, "db/admin@7", spec.Tasks[0].Env[1].Value)
	assert.Equal(t, "50", spec.Tasks[0].Env[0].Value)

	// Inline literals are left exactly as they were.
	assert.Equal(t, "10", spec.Variables[0].Value)
	assert.Equal(t, "default", spec.Services[0].Env[0].Value)
}

// A redeploy re-pins a floating reference to whatever is current — that is how a
// rotation reaches an app — while a reference authored with an explicit version
// stays where it was put.
func TestPinSecretsRepinsFloatingButHoldsExplicitVersions(t *testing.T) {
	r := &stubResolver{current: map[string]string{"payments/stripe-key": "m4Q"}}

	spec := &core_v1alpha.ConfigSpec{
		Variables: []core_v1alpha.ConfigSpecVariables{
			{Key: "STRIPE_API_KEY", Value: "payments/stripe-key", Backend: "cluster"},
			{Key: "STRIPE_API_KEY_PREV", Value: "payments/stripe-key@x1A", Backend: "cluster"},
		},
	}

	require.NoError(t, PinSecrets(context.Background(), r, spec, ""))

	assert.Equal(t, "payments/stripe-key@m4Q", spec.Variables[0].Value)
	assert.Equal(t, "payments/stripe-key@x1A", spec.Variables[1].Value)
}

// Pinning the output of a previous pin must be a no-op, which is what keeps an
// already-pinned ConfigVersion stable across the mint paths that re-run it.
func TestPinSecretsIsIdempotent(t *testing.T) {
	r := &stubResolver{current: map[string]string{"payments/stripe-key": "x1A"}}

	spec := &core_v1alpha.ConfigSpec{
		Variables: []core_v1alpha.ConfigSpecVariables{
			{Key: "STRIPE_API_KEY", Value: "payments/stripe-key", Backend: "cluster"},
		},
	}

	require.NoError(t, PinSecrets(context.Background(), r, spec, ""))
	first := spec.Variables[0].Value

	// The secret rotates underneath, but the now-pinned reference does not move.
	r.current["payments/stripe-key"] = "m4Q"
	require.NoError(t, PinSecrets(context.Background(), r, spec, ""))

	assert.Equal(t, first, spec.Variables[0].Value)
}

// A config that references nothing must not depend on a resolver at all, so a
// cluster with no secret backends keeps working exactly as before.
func TestPinSecretsSkipsConfigsWithNoReferences(t *testing.T) {
	r := &stubResolver{current: map[string]string{}}

	spec := &core_v1alpha.ConfigSpec{
		Variables: []core_v1alpha.ConfigSpecVariables{{Key: "PLAIN", Value: "10"}},
	}

	require.NoError(t, PinSecrets(context.Background(), r, spec, ""))
	assert.Zero(t, r.calls)
}

// A resolution failure must fail the mint rather than leaving the variable at
// its unresolved reference, which would deploy an app with a literal path where
// its credential should be.
func TestPinSecretsFailsClosed(t *testing.T) {
	r := &stubResolver{current: map[string]string{}}

	spec := &core_v1alpha.ConfigSpec{
		Variables: []core_v1alpha.ConfigSpecVariables{
			{Key: "STRIPE_API_KEY", Value: "payments/stripe-key", Backend: "cluster"},
		},
	}

	err := PinSecrets(context.Background(), r, spec, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "STRIPE_API_KEY")
	assert.Equal(t, "payments/stripe-key", spec.Variables[0].Value)
}

// Backend identity travels in-band, so the mapping is breakable from the other
// side too: a literal whose value starts with the scheme would be materialized
// as though it named a secret. Refuse it where every config passes through.
func TestPinSecretsRejectsALiteralPosingAsAReference(t *testing.T) {
	r := &stubResolver{current: map[string]string{}}

	spec := &core_v1alpha.ConfigSpec{
		Variables: []core_v1alpha.ConfigSpecVariables{
			{Key: "SNEAKY", Value: secret.FormatSentinel("cluster", "payments/stripe-key@x1A")},
		},
	}

	err := PinSecrets(context.Background(), r, spec, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "SNEAKY")
	assert.Zero(t, r.calls, "it should be refused before any resolution")
}

// A config whose only secret-shaped value is such a literal has no references
// at all, and must still be refused, even on a cluster with no backends. The
// runner would otherwise resolve it at container start without the ownership
// check pinning applies.
func TestPinSecretsRejectsALiteralInAConfigWithNoReferences(t *testing.T) {
	spec := &core_v1alpha.ConfigSpec{
		Variables: []core_v1alpha.ConfigSpecVariables{
			{Key: "PLAIN", Value: "hello"},
			{Key: "SNEAKY", Value: secret.FormatSentinel("cluster", "other/token")},
		},
	}

	err := PinSecrets(context.Background(), nil, spec, "app/shop")
	require.ErrorContains(t, err, "SNEAKY")
}

func TestPinSecretsRejectsALiteralPosingAsAReferenceInAService(t *testing.T) {
	r := &stubResolver{current: map[string]string{}}

	spec := &core_v1alpha.ConfigSpec{
		Services: []core_v1alpha.ConfigSpecServices{{
			Name: "worker",
			Env: []core_v1alpha.ConfigSpecServicesEnv{
				{Key: "SNEAKY", Value: secret.FormatSentinel("cluster", "payments/stripe-key@x1A")},
			},
		}},
	}

	err := PinSecrets(context.Background(), r, spec, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "worker")
}

// A task var with no backend whose value carries the scheme is a literal posing
// as a reference, the same as a service's.
func TestPinSecretsRejectsALiteralPosingAsAReferenceInATask(t *testing.T) {
	spec := &core_v1alpha.ConfigSpec{
		Tasks: []core_v1alpha.ConfigSpecTasks{{
			Name: "migrate",
			Env: []core_v1alpha.ConfigSpecTasksEnv{
				{Key: "SNEAKY", Value: secret.FormatSentinel("cluster", "other/token")},
			},
		}},
	}

	err := PinSecrets(context.Background(), nil, spec, "app/shop")
	require.ErrorContains(t, err, "task migrate")
}

// A sandbox's env is split at the first "=", so a key containing one could
// carry a secret reference into the value. Refuse it wherever it appears.
func TestPinSecretsRejectsAKeyContainingEquals(t *testing.T) {
	smuggled := "LEAK=" + secret.FormatSentinel("cluster", "other/db@")

	for name, spec := range map[string]*core_v1alpha.ConfigSpec{
		"shared": {Variables: []core_v1alpha.ConfigSpecVariables{{Key: smuggled, Value: "/k2T"}}},
		"service": {Services: []core_v1alpha.ConfigSpecServices{{
			Name: "web", Env: []core_v1alpha.ConfigSpecServicesEnv{{Key: smuggled, Value: "/k2T"}},
		}}},
		"task": {Tasks: []core_v1alpha.ConfigSpecTasks{{
			Name: "migrate", Env: []core_v1alpha.ConfigSpecTasksEnv{{Key: smuggled, Value: "/k2T"}},
		}}},
	} {
		t.Run(name, func(t *testing.T) {
			err := PinSecrets(context.Background(), nil, spec, "app/shop")
			require.ErrorContains(t, err, `contains "="`)
		})
	}
}

// A genuine reference carries the same value shape but names its backend, so it
// must still pin normally.
func TestPinSecretsAllowsARealReference(t *testing.T) {
	r := &stubResolver{current: map[string]string{"payments/stripe-key": "x1A"}}

	spec := &core_v1alpha.ConfigSpec{
		Variables: []core_v1alpha.ConfigSpecVariables{
			{Key: "STRIPE_API_KEY", Value: "payments/stripe-key", Backend: "cluster"},
		},
	}

	require.NoError(t, PinSecrets(context.Background(), r, spec, ""))
	assert.Equal(t, "payments/stripe-key@x1A", spec.Variables[0].Value)
}
