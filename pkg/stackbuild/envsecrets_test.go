package stackbuild

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moby/buildkit/client/llb"
	"github.com/moby/buildkit/solver/pb"
	digest "github.com/opencontainers/go-digest"
	"github.com/stretchr/testify/require"
)

// stepsByName marshals a state and returns each exec op by its custom name.
func stepsByName(t *testing.T, st llb.State) map[string]*pb.ExecOp {
	t.Helper()
	def, err := st.Marshal(context.Background())
	require.NoError(t, err)

	steps := map[string]*pb.ExecOp{}
	for _, dt := range def.Def {
		var op pb.Op
		require.NoError(t, op.Unmarshal(dt))
		exec := op.GetExec()
		if exec == nil {
			continue
		}
		name := def.Metadata[digest.FromBytes(dt)].Description["llb.customname"]
		steps[name] = exec
	}
	return steps
}

// A sensitive var reaches the steps that see user env as a secret in the
// step's environment, and never as plain env, which would put its value in the
// layer metadata and the cache key.
func TestEnvSecretsReachNextBuildAndOnBuildAsSecrets(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.json"),
		[]byte(`{"name":"app","dependencies":{"next":"14.0.0"},"scripts":{"build":"next build","start":"next start"}}`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package-lock.json"), []byte("{}"), 0o644))

	stack := &NodeStack{MetaStack: MetaStack{dir: dir}}
	require.True(t, stack.Detect())
	opts := BuildOptions{
		EnvVars:    map[string]string{"NEXT_PUBLIC_FOO": "bar"},
		EnvSecrets: []Secret{{ID: "API_KEY", Env: "API_KEY"}},
		OnBuild:    []string{"./scripts/warm-cache"},
	}
	stack.Init(opts)
	state, err := stack.GenerateLLB(context.Background(), dir, opts)
	require.NoError(t, err)

	steps := stepsByName(t, *state)
	for _, name := range []string{"[phase] Building Next.js application", "[phase] Application onbuild: ./scripts/warm-cache"} {
		exec, ok := steps[name]
		require.True(t, ok, "missing step %q", name)
		require.Len(t, exec.Secretenv, 1, name)
		require.Equal(t, "API_KEY", exec.Secretenv[0].ID)
		require.Equal(t, "API_KEY", exec.Secretenv[0].Name)
		require.Contains(t, exec.Meta.Env, "NEXT_PUBLIC_FOO=bar", "plain vars still arrive as env")
	}

	for name, exec := range steps {
		for _, kv := range exec.Meta.Env {
			require.False(t, strings.HasPrefix(kv, "API_KEY="), "step %q sets API_KEY as plain env", name)
		}
	}
}
