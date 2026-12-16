package sandbox

import (
	"testing"

	"github.com/stretchr/testify/assert"

	compute "miren.dev/runtime/api/compute/compute_v1alpha"
	"miren.dev/runtime/pkg/secret"
)

// The marker and every typed secret make it from the spec to the materializer;
// dropping either would quietly fall back to resolving sentinels in env.
func TestContainerEnvCarriesTypedSecrets(t *testing.T) {
	co := &compute.SandboxSpecContainer{
		Env:          []string{"MODE=production"},
		SecretsTyped: true,
		Secret: []compute.SandboxSpecContainerSecret{
			{Backend: "cluster", Ref: "shop/db@x1A", Env: "DB"},
		},
	}

	assert.Equal(t, secret.ContainerEnv{
		Env:     []string{"MODE=production"},
		Secrets: []secret.EnvSecret{{Key: "DB", Backend: "cluster", Ref: "shop/db@x1A"}},
		Typed:   true,
	}, containerEnv(co))
}
