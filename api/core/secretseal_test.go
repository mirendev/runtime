package compute

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"miren.dev/runtime/api/core/core_v1alpha"
	"miren.dev/runtime/pkg/secret"
)

// stubSealer records what it was asked to seal and resolves what it sealed at
// version "s1".
type stubSealer struct {
	stubResolver
	sealed map[string]string
	owners map[string]string
	fail   error
}

func newStubSealer() *stubSealer {
	return &stubSealer{
		stubResolver: stubResolver{current: map[string]string{}},
		sealed:       map[string]string{},
		owners:       map[string]string{},
	}
}

func (s *stubSealer) Seal(ctx context.Context, app, path string, value []byte) (string, string, error) {
	if s.fail != nil {
		return "", "", s.fail
	}
	s.sealed[path] = string(value)
	s.owners[path] = app
	s.current[path] = "s1"
	return secret.ClusterBackendName, path, nil
}

func TestPinSecretsSealsSensitiveLiterals(t *testing.T) {
	s := newStubSealer()
	spec := &core_v1alpha.ConfigSpec{
		Variables: []core_v1alpha.ConfigSpecVariables{
			{Key: "LOG_LEVEL", Value: "debug"},
			{Key: "DATABASE_PASSWORD", Value: "hunter2", Sensitive: true},
		},
		Services: []core_v1alpha.ConfigSpecServices{{
			Name: "worker",
			Env: []core_v1alpha.ConfigSpecServicesEnv{
				{Key: "QUEUE", Value: "default"},
				{Key: "SIGNING_KEY", Value: "s3cret", Sensitive: true},
			},
		}},
		Tasks: []core_v1alpha.ConfigSpecTasks{{
			Name: "worker",
			Env: []core_v1alpha.ConfigSpecTasksEnv{
				{Key: "BATCH", Value: "50"},
				{Key: "SIGNING_KEY", Value: "t4sk", Sensitive: true},
			},
		}},
	}

	require.NoError(t, PinSecrets(context.Background(), s, spec, "app/shop"))

	assert.Equal(t, map[string]string{
		"shop/DATABASE_PASSWORD":        "hunter2",
		"shop/worker/SIGNING_KEY":       "s3cret",
		"shop/tasks/worker/SIGNING_KEY": "t4sk",
	}, s.sealed, "a task and a service with the same name and key get separate secrets")
	assert.Equal(t, "app/shop", s.owners["shop/DATABASE_PASSWORD"])

	assert.Equal(t, core_v1alpha.ConfigSpecVariables{Key: "LOG_LEVEL", Value: "debug"}, spec.Variables[0])
	assert.Equal(t, secret.ClusterBackendName, spec.Variables[1].Backend)
	assert.Equal(t, "shop/DATABASE_PASSWORD@s1", spec.Variables[1].Value, "sealed values are pinned like any reference")
	assert.True(t, spec.Variables[1].Sensitive)

	assert.Equal(t, "default", spec.Services[0].Env[0].Value)
	assert.Equal(t, secret.ClusterBackendName, spec.Services[0].Env[1].Backend)
	assert.Equal(t, "shop/worker/SIGNING_KEY@s1", spec.Services[0].Env[1].Value)

	assert.Equal(t, "50", spec.Tasks[0].Env[0].Value)
	assert.Equal(t, secret.ClusterBackendName, spec.Tasks[0].Env[1].Backend)
	assert.Equal(t, "shop/tasks/worker/SIGNING_KEY@s1", spec.Tasks[0].Env[1].Value)
}

func TestPinSecretsLeavesExistingReferencesAndEmptyValuesAlone(t *testing.T) {
	s := newStubSealer()
	s.current["payments/stripe-key"] = "x1A"
	spec := &core_v1alpha.ConfigSpec{
		Variables: []core_v1alpha.ConfigSpecVariables{
			{Key: "STRIPE_KEY", Value: "payments/stripe-key", Backend: "cluster", Sensitive: true},
			{Key: "UNSET_TOKEN", Sensitive: true},
		},
	}

	require.NoError(t, PinSecrets(context.Background(), s, spec, "app/shop"))

	assert.Empty(t, s.sealed)
	assert.Equal(t, "payments/stripe-key@x1A", spec.Variables[0].Value)
	assert.Equal(t, "", spec.Variables[1].Value)
	assert.Equal(t, "", spec.Variables[1].Backend)
}

func TestPinSecretsFailsTheWriteWhenSealingFails(t *testing.T) {
	s := newStubSealer()
	s.fail = secret.ErrNotOwned
	spec := &core_v1alpha.ConfigSpec{
		Variables: []core_v1alpha.ConfigSpecVariables{
			{Key: "DATABASE_PASSWORD", Value: "hunter2", Sensitive: true},
		},
	}

	err := PinSecrets(context.Background(), s, spec, "app/shop")
	require.Error(t, err)
	assert.True(t, errors.Is(err, secret.ErrNotOwned))
	assert.Contains(t, err.Error(), "DATABASE_PASSWORD")
}

// A plain Resolver can't seal, which is every caller but the coordinator.
func TestPinSecretsWithoutASealerLeavesSensitiveLiteralsInline(t *testing.T) {
	spec := &core_v1alpha.ConfigSpec{
		Variables: []core_v1alpha.ConfigSpecVariables{
			{Key: "DATABASE_PASSWORD", Value: "hunter2", Sensitive: true},
		},
	}

	require.NoError(t, PinSecrets(context.Background(), &stubResolver{}, spec, "app/shop"))
	assert.Equal(t, "hunter2", spec.Variables[0].Value)
}
