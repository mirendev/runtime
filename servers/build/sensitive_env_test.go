package build

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"miren.dev/runtime/api/core/core_v1alpha"
	"miren.dev/runtime/pkg/secret"
	"miren.dev/runtime/pkg/stackbuild"
)

func TestMergeSensitiveIntoBuildSecretsLetsDeclaredBuildSecretsWin(t *testing.T) {
	declared := map[string][]byte{"GITHUB_TOKEN": []byte("declared")}
	values := map[string][]byte{
		"GITHUB_TOKEN":      []byte("from-env"),
		"DATABASE_PASSWORD": []byte("hunter2"),
	}

	envSecrets, merged := mergeSensitiveIntoBuildSecrets(values, declared)

	assert.Equal(t, []stackbuild.Secret{{ID: "DATABASE_PASSWORD", Env: "DATABASE_PASSWORD"}}, envSecrets)
	assert.Equal(t, "declared", string(merged["GITHUB_TOKEN"]))
	assert.Equal(t, "hunter2", string(merged["DATABASE_PASSWORD"]))
}

func TestMergeSensitiveIntoBuildSecretsWithNoDeclaredSecrets(t *testing.T) {
	envSecrets, merged := mergeSensitiveIntoBuildSecrets(map[string][]byte{"B": []byte("2"), "A": []byte("1")}, nil)

	assert.Equal(t, []stackbuild.Secret{{ID: "A", Env: "A"}, {ID: "B", Env: "B"}}, envSecrets)
	assert.Len(t, merged, 2)
}

func TestDockerfileSensitiveArgWarnings(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "deploy"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "deploy", "Dockerfile"), []byte(`FROM alpine
ARG NODE_ENV=production
arg DATABASE_PASSWORD
ARG API_KEY=default OTHER
ARG DATABASE_PASSWORD
RUN echo hi
`), 0o644))

	sensitive := map[string][]byte{"DATABASE_PASSWORD": nil, "API_KEY": nil, "UNUSED_TOKEN": nil}
	warnings := dockerfileSensitiveArgWarnings(dir, "deploy/Dockerfile", sensitive)

	require.Len(t, warnings, 2, "one per sensitive ARG, even when declared twice")
	assert.Contains(t, warnings[0], "ARG DATABASE_PASSWORD")
	assert.Contains(t, warnings[0], "RUN --mount=type=secret,id=DATABASE_PASSWORD,env=DATABASE_PASSWORD")
	assert.Contains(t, warnings[1], "ARG API_KEY")
}

func TestDockerfileSensitiveArgWarningsStaysInsideTheContext(t *testing.T) {
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "Dockerfile"), []byte("ARG DATABASE_PASSWORD\n"), 0o644))
	ctxDir := filepath.Join(outside, "ctx")
	require.NoError(t, os.MkdirAll(ctxDir, 0o755))

	warnings := dockerfileSensitiveArgWarnings(ctxDir, "../Dockerfile", map[string][]byte{"DATABASE_PASSWORD": nil})
	assert.Empty(t, warnings)
}

func TestResolveSensitiveBuildEnvResolvesReferencesForTheirOwnApp(t *testing.T) {
	b := &Builder{Secrets: ownedResolver{owner: "app/shop", value: "resolved"}}
	vars := []core_v1alpha.ConfigSpecVariables{
		{Key: "INLINE", Value: "literal", Sensitive: true},
		{Key: "SEALED", Value: "shop/SEALED@s1", Backend: secret.ClusterBackendName, Sensitive: true},
	}

	values, err := b.resolveSensitiveBuildEnv(context.Background(), vars, "app/shop")
	require.NoError(t, err)
	assert.Equal(t, "literal", string(values["INLINE"]))
	assert.Equal(t, "resolved", string(values["SEALED"]))

	_, err = b.resolveSensitiveBuildEnv(context.Background(), vars, "app/other")
	require.Error(t, err)
	assert.ErrorIs(t, err, secret.ErrOwnedByOtherApp)
}

// An operator's unowned secret can sit at an app's seal path. Nothing sealed
// it, so it is a hand-written reference and stays out of the build.
func TestResolveSensitiveBuildEnvLeavesUnownedSecretsOut(t *testing.T) {
	b := &Builder{Log: slog.New(slog.DiscardHandler), Secrets: ownedResolver{owner: "", value: "shared"}}
	vars := []core_v1alpha.ConfigSpecVariables{
		{Key: "STRIPE_KEY", Value: "shop/STRIPE_KEY@s1", Backend: secret.ClusterBackendName, Sensitive: true},
	}

	values, err := b.resolveSensitiveBuildEnv(context.Background(), vars, "app/shop")
	require.NoError(t, err)
	assert.NotContains(t, values, "STRIPE_KEY")
}

type ownedResolver struct {
	owner string
	value string
}

func (r ownedResolver) ResolveRef(ctx context.Context, backend, ref string) (secret.SecretValue, error) {
	return secret.SecretValue{Ref: ref, Bytes: []byte(r.value), Owner: r.owner}, nil
}
