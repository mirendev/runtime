package deployment

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"miren.dev/runtime/api/core/core_v1alpha"
	"miren.dev/runtime/pkg/entity"
	"miren.dev/runtime/pkg/entity/testutils"
)

// The startup tier only orders cold starts, so changing it must update the
// running pool in place rather than replacing its sandboxes, and dropping it
// from app.toml must clear it rather than leave the old tier behind.
func TestStartupTierAppliesToPoolInPlace(t *testing.T) {
	ctx := context.Background()
	server, cleanup := testutils.NewInMemEntityServer(t)
	t.Cleanup(cleanup)

	app := &core_v1alpha.App{Project: entity.Id("project-1")}
	appID, err := server.Client.Create(ctx, "test-app", app)
	require.NoError(t, err)
	app.ID = appID

	launcher := newTestLauncher(testutils.TestLogger(t), server.EAC)

	deploy := func(name, tier string) {
		t.Helper()
		cvID, err := server.Client.Create(ctx, name+"-cfg", &core_v1alpha.ConfigVersion{
			App: app.ID,
			Spec: core_v1alpha.ConfigSpec{
				StartupTier: tier,
				Services: []core_v1alpha.ConfigSpecServices{{
					Name:        "web",
					Concurrency: core_v1alpha.ConfigSpecServicesConcurrency{Mode: "fixed", NumInstances: 1},
				}},
			},
		})
		require.NoError(t, err)
		verID, err := server.Client.Create(ctx, name, &core_v1alpha.AppVersion{
			App: app.ID, Version: name, ImageUrl: "test:latest", ConfigVersion: cvID,
		})
		require.NoError(t, err)
		app.ActiveVersion = verID
		require.NoError(t, server.Client.Update(ctx, app))
		require.NoError(t, launcher.Reconcile(ctx, app, nil))
	}

	deploy("v1", "4")
	pools := listAllPools(t, ctx, server)
	require.Len(t, pools, 1)
	poolID := pools[0].ID
	assert.Equal(t, "4", pools[0].StartupTier, "a new pool takes the app's tier")

	deploy("v2", "6")
	pools = listAllPools(t, ctx, server)
	require.Len(t, pools, 1, "a tier change must not replace the pool")
	assert.Equal(t, poolID, pools[0].ID)
	assert.Equal(t, "6", pools[0].StartupTier)

	deploy("v3", "")
	pools = listAllPools(t, ctx, server)
	require.Len(t, pools, 1)
	assert.Empty(t, pools[0].StartupTier, "removing startup_tier returns the pool to its default")
}
