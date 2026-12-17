package sandboxpool

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"miren.dev/runtime/api/compute/compute_v1alpha"
	"miren.dev/runtime/api/core/core_v1alpha"
	"miren.dev/runtime/api/entityserver"
	"miren.dev/runtime/pkg/controller"
	"miren.dev/runtime/pkg/entity"
	"miren.dev/runtime/pkg/entity/testutils"
	"miren.dev/runtime/pkg/entity/types"
)

func TestManagerRejectsDiskBackedPreviewPool(t *testing.T) {
	for _, marked := range []bool{false, true} {
		t.Run(fmt.Sprintf("marked-%t", marked), func(t *testing.T) {
			ctx := context.Background()
			server, cleanup := testutils.NewInMemEntityServer(t)
			defer cleanup()
			verID, err := server.Client.Create(ctx, "preview", &core_v1alpha.AppVersion{EphemeralLabel: "pr-2"})
			require.NoError(t, err)
			pool := &compute_v1alpha.SandboxPool{Ephemeral: marked, Service: "web", SandboxSpec: compute_v1alpha.SandboxSpec{Version: verID, Volume: []compute_v1alpha.SandboxSpecVolume{{Name: "production", Provider: "miren"}}}}
			manager := NewManager(testutils.TestLogger(t), server.EAC)
			require.ErrorContains(t, manager.createSandbox(ctx, pool, 0), "ephemeral deployments do not support disks")
			resp, err := server.EAC.List(ctx, entity.Ref(entity.EntityKind, compute_v1alpha.KindSandbox))
			require.NoError(t, err)
			require.Empty(t, resp.Values())
		})
	}
}

// TestManagerScaleUpFromZero tests that the manager creates sandboxes
// when the pool has DesiredInstances > 0 and no existing sandboxes
func TestManagerScaleUpFromZero(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	// Create a sandbox pool with desired instances
	pool := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 3,
		CurrentInstances: 0,
		ReadyInstances:   0,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: entity.Id("ver-1"),
			Container: []compute_v1alpha.SandboxSpecContainer{
				{
					Image: "test:latest",
					Env:   []string{"TEST=value"},
				},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "test-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Create manager and run reconciliation
	manager := NewManager(log, server.EAC)
	reconcilePool(t, ctx, server, manager, pool)

	// Verify 3 sandboxes were created
	sandboxes := listSandboxesForPool(t, ctx, server, pool)
	assert.Equal(t, 3, len(sandboxes), "should create 3 sandboxes")

	// Verify all sandboxes have correct labels and specs
	for _, sb := range sandboxes {
		assert.Equal(t, compute_v1alpha.PENDING, sb.Status, "new sandboxes should be PENDING")
		assert.Equal(t, pool.SandboxSpec.Version, sb.Spec.Version, "sandbox should use pool version")
		require.NotEmpty(t, sb.Spec.Container, "sandbox should have containers")
		assert.Equal(t, "test:latest", sb.Spec.Container[0].Image, "sandbox should use pool image")

		// Check labels by fetching entity
		labels := getEntityLabels(t, ctx, server, sb.ID)
		serviceLabel := getLabel(labels, "service")
		assert.Equal(t, "web", serviceLabel, "sandbox should have service label")
		poolLabel := getLabel(labels, "pool")
		assert.Equal(t, poolID.String(), poolLabel, "sandbox should have pool label")
	}

	// Verify pool status was updated
	updatedPool := getPool(t, ctx, server, poolID)
	assert.Equal(t, int64(3), updatedPool.CurrentInstances, "pool should reflect current count")
	assert.Equal(t, int64(0), updatedPool.ReadyInstances, "no sandboxes are running yet")
}

// TestManagerScaleUpPartial tests that the manager only creates
// the difference when some sandboxes already exist
func TestManagerScaleUpPartial(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	// Create pool
	pool := &compute_v1alpha.SandboxPool{
		Service:          "api",
		DesiredInstances: 5,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: entity.Id("ver-1"),
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "test-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Create 2 existing sandboxes for this pool
	for i := range 2 {
		sb := &compute_v1alpha.Sandbox{
			Status: compute_v1alpha.RUNNING,
			Spec:   pool.SandboxSpec,
		}
		_, err := server.Client.Create(ctx, fmt.Sprintf("existing-sb-%d", i), sb,
			entityserver.WithLabels(types.LabelSet("service", "api", "pool", poolID.String())))
		require.NoError(t, err)
	}

	// Run reconciliation
	manager := NewManager(log, server.EAC)
	reconcilePool(t, ctx, server, manager, pool)

	// Verify total is now 5 (2 existing + 3 new)
	sandboxes := listSandboxesForPool(t, ctx, server, pool)
	assert.Equal(t, 5, len(sandboxes), "should have 5 total sandboxes")

	// Count RUNNING vs PENDING
	running := 0
	pending := 0
	for _, sb := range sandboxes {
		switch sb.Status {
		case compute_v1alpha.RUNNING:
			running++
		case compute_v1alpha.PENDING:
			pending++
		case compute_v1alpha.NOT_READY, compute_v1alpha.STOPPED, compute_v1alpha.DEAD:
			// Not counted in this assertion.
		}
	}

	assert.Equal(t, 2, running, "should have 2 running (existing)")
	assert.Equal(t, 3, pending, "should have 3 pending (newly created)")

	// Verify pool status
	updatedPool := getPool(t, ctx, server, poolID)
	assert.Equal(t, int64(5), updatedPool.CurrentInstances)
	assert.Equal(t, int64(2), updatedPool.ReadyInstances, "only RUNNING sandboxes are ready")
}

// TestManagerServiceIsolation tests that pools for different services
// don't interfere with each other
func TestManagerServiceIsolation(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	// Create two pools for different services
	pool1 := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 2,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: entity.Id("ver-1"),
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}
	pool1ID, err := server.Client.Create(ctx, "pool-web", pool1)
	require.NoError(t, err)
	pool1.ID = pool1ID

	pool2 := &compute_v1alpha.SandboxPool{
		Service:          "worker",
		DesiredInstances: 3,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: entity.Id("ver-1"),
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}
	pool2ID, err := server.Client.Create(ctx, "pool-worker", pool2)
	require.NoError(t, err)
	pool2.ID = pool2ID

	// Run reconciliation for both
	manager := NewManager(log, server.EAC)
	err = manager.Reconcile(ctx, pool1, nil)
	require.NoError(t, err)
	err = manager.Reconcile(ctx, pool2, nil)
	require.NoError(t, err)

	// Verify each pool has correct count
	webSandboxes := listSandboxesForPool(t, ctx, server, pool1)
	workerSandboxes := listSandboxesForPool(t, ctx, server, pool2)

	assert.Equal(t, 2, len(webSandboxes), "web pool should have 2 sandboxes")
	assert.Equal(t, 3, len(workerSandboxes), "worker pool should have 3 sandboxes")

	// Verify sandboxes have correct service labels
	for _, sb := range webSandboxes {
		labels := getEntityLabels(t, ctx, server, sb.ID)
		assert.Equal(t, "web", getLabel(labels, "service"))
	}

	for _, sb := range workerSandboxes {
		labels := getEntityLabels(t, ctx, server, sb.ID)
		assert.Equal(t, "worker", getLabel(labels, "service"))
	}
}

// TestManagerVersionFiltering tests that sandboxes with the correct pool label
// are counted regardless of their spec version. This reflects pool-based membership:
// when a pool's SandboxSpec.Version is updated during reuse, existing sandboxes
// (with the old version) must still be visible to the pool.
func TestManagerVersionFiltering(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	pool := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 3,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: entity.Id("ver-2"),
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:v2"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "test-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Create 2 sandboxes with old version but correct pool label.
	// These should be counted as pool members (pool label is authoritative).
	for i := range 2 {
		sb := &compute_v1alpha.Sandbox{
			Status: compute_v1alpha.RUNNING,
			Spec: compute_v1alpha.SandboxSpec{
				Version: entity.Id("ver-1"),
				Container: []compute_v1alpha.SandboxSpecContainer{
					{Image: "test:v1"},
				},
			},
		}
		_, err := server.Client.Create(ctx, fmt.Sprintf("old-sb-%d", i), sb,
			entityserver.WithLabels(types.LabelSet("service", "web", "pool", poolID.String())))
		require.NoError(t, err)
	}

	// Run reconciliation
	manager := NewManager(log, server.EAC)
	reconcilePool(t, ctx, server, manager, pool)

	// Pool sees 2 existing RUNNING sandboxes (old version, correct pool label).
	// It needs 3 total, so it creates 1 more.
	sandboxes := listSandboxesForPool(t, ctx, server, pool)
	assert.Equal(t, 3, len(sandboxes), "should have 3 total sandboxes (2 old + 1 new)")

	ver2Count := 0
	for _, sb := range sandboxes {
		if sb.Spec.Version.String() == "ver-2" {
			ver2Count++
		}
	}
	assert.Equal(t, 1, ver2Count, "should create 1 new sandbox with new version")

	// Pool status should reflect all 3 sandboxes
	updatedPool := getPool(t, ctx, server, poolID)
	assert.Equal(t, int64(3), updatedPool.CurrentInstances, "should count all pool-labeled sandboxes")
}

// TestManagerStatusOnlyUpdate tests that reconciliation doesn't create
// sandboxes when actual == desired, but still updates status
func TestManagerStatusOnlyUpdate(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	pool := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 2,
		CurrentInstances: 0, // Stale status
		ReadyInstances:   0,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: entity.Id("ver-1"),
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "test-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Create 2 existing sandboxes (1 running, 1 pending)
	sb1 := &compute_v1alpha.Sandbox{
		Status: compute_v1alpha.RUNNING,
		Spec:   pool.SandboxSpec,
	}
	_, err = server.Client.Create(ctx, "sb1", sb1,
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", poolID.String())))
	require.NoError(t, err)

	sb2 := &compute_v1alpha.Sandbox{
		Status: compute_v1alpha.PENDING,
		Spec:   pool.SandboxSpec,
	}
	_, err = server.Client.Create(ctx, "sb2", sb2,
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", poolID.String())))
	require.NoError(t, err)

	// Run reconciliation
	manager := NewManager(log, server.EAC)
	reconcilePool(t, ctx, server, manager, pool)

	// Should not create new sandboxes
	sandboxes := listSandboxesForPool(t, ctx, server, pool)
	assert.Equal(t, 2, len(sandboxes), "should not create new sandboxes")

	// Verify pool status was updated correctly
	updatedPool := getPool(t, ctx, server, poolID)
	assert.Equal(t, int64(2), updatedPool.CurrentInstances, "should update current count")
	assert.Equal(t, int64(1), updatedPool.ReadyInstances, "should count only RUNNING")
}

// TestManagerNoUpdateWhenStatusUnchanged tests that Put is not called
// when status values haven't changed
func TestManagerNoUpdateWhenStatusUnchanged(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	pool := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 1,
		CurrentInstances: 1,
		ReadyInstances:   1,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: entity.Id("ver-1"),
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "test-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Create 1 running sandbox
	sb := &compute_v1alpha.Sandbox{
		Status: compute_v1alpha.RUNNING,
		Spec:   pool.SandboxSpec,
	}
	_, err = server.Client.Create(ctx, "sb", sb,
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", poolID.String())))
	require.NoError(t, err)

	// Run reconciliation
	manager := NewManager(log, server.EAC)
	reconcilePool(t, ctx, server, manager, pool)

	// Get pool again and verify status is correct
	finalPool := getPool(t, ctx, server, poolID)

	// Status should still be correct
	assert.Equal(t, int64(1), finalPool.CurrentInstances)
	assert.Equal(t, int64(1), finalPool.ReadyInstances)

	// The implementation should skip Put when values unchanged,
	// but we can't easily verify this without instrumentation.
	// At minimum, verify values are still correct.
}

// TestManagerScaleDownIdle tests that the manager stops idle sandboxes
// when actual > desired and sandboxes have been idle longer than ScaleDownDelay
func TestManagerScaleDownIdle(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	// Create AppVersion with auto mode concurrency (2 minute scale-down delay)
	appVer := &core_v1alpha.AppVersion{
		App:     entity.Id("app-1"),
		Version: "v1",
		Config: core_v1alpha.Config{
			Services: []core_v1alpha.Services{
				{
					Name: "web",
					ServiceConcurrency: core_v1alpha.ServiceConcurrency{
						Mode:                "auto",
						RequestsPerInstance: 10,
						ScaleDownDelay:      "2m",
					},
				},
			},
		},
	}
	appVerID, err := server.Client.Create(ctx, "app-ver-1", appVer)
	require.NoError(t, err)

	// Create a sandbox pool
	pool := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 1, // Want to scale down to 1
		CurrentInstances: 0,
		ReadyInstances:   0,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: appVerID,
			Container: []compute_v1alpha.SandboxSpecContainer{
				{
					Image: "test:latest",
					Env:   []string{"TEST=value"},
				},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "test-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Create 3 RUNNING sandboxes with different LastActivity times
	now := time.Now()

	// Sandbox 1: idle for 5 minutes (should be retired)
	sb1 := &compute_v1alpha.Sandbox{
		Status:       compute_v1alpha.RUNNING,
		LastActivity: now.Add(-5 * time.Minute),
		Spec:         pool.SandboxSpec,
	}
	sb1ID, err := server.Client.Create(ctx, "sb-1", sb1,
		entityserver.WithLabels(types.LabelSet("service", pool.Service, "pool", poolID.String())))
	require.NoError(t, err)
	sb1.ID = sb1ID

	// Sandbox 2: idle for 3 minutes (should be retired)
	sb2 := &compute_v1alpha.Sandbox{
		Status:       compute_v1alpha.RUNNING,
		LastActivity: now.Add(-3 * time.Minute),
		Spec:         pool.SandboxSpec,
	}
	sb2ID, err := server.Client.Create(ctx, "sb-2", sb2,
		entityserver.WithLabels(types.LabelSet("service", pool.Service, "pool", poolID.String())))
	require.NoError(t, err)
	sb2.ID = sb2ID

	// Sandbox 3: active recently (should NOT be retired)
	sb3 := &compute_v1alpha.Sandbox{
		Status:       compute_v1alpha.RUNNING,
		LastActivity: now.Add(-30 * time.Second),
		Spec:         pool.SandboxSpec,
	}
	sb3ID, err := server.Client.Create(ctx, "sb-3", sb3,
		entityserver.WithLabels(types.LabelSet("service", pool.Service, "pool", poolID.String())))
	require.NoError(t, err)
	sb3.ID = sb3ID

	// Create manager and run reconciliation
	manager := NewManager(log, server.EAC)
	reconcilePool(t, ctx, server, manager, pool)

	// Verify pool status was updated
	finalPool := getPool(t, ctx, server, pool.ID)
	assert.Equal(t, int64(1), finalPool.CurrentInstances, "should have 1 sandbox after scale-down")
	assert.Equal(t, int64(1), finalPool.ReadyInstances, "should have 1 ready sandbox")

	// Verify the correct sandbox remained (sb3 - the recently active one)
	sandboxes := listSandboxesForPool(t, ctx, server, pool)
	require.Len(t, sandboxes, 1, "should have exactly 1 sandbox remaining")
	assert.Equal(t, sb3.ID, sandboxes[0].ID, "recently active sandbox should remain")
	assert.Equal(t, compute_v1alpha.RUNNING, sandboxes[0].Status, "remaining sandbox should still be RUNNING")
}

// TestManagerScaleDownFixedModeProactive tests that fixed mode pools
// MUST scale down when desired < actual (proactive scale-down for deployments)
// even though they don't opportunistically scale down based on idle time
func TestManagerScaleDownFixedModeProactive(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	// Create AppVersion with fixed mode concurrency
	appVer := &core_v1alpha.AppVersion{
		App:     entity.Id("app-1"),
		Version: "v1",
		Config: core_v1alpha.Config{
			Services: []core_v1alpha.Services{
				{
					Name: "web",
					ServiceConcurrency: core_v1alpha.ServiceConcurrency{
						Mode:         "fixed",
						NumInstances: 3,
					},
				},
			},
		},
	}
	appVerID, err := server.Client.Create(ctx, "app-ver-1", appVer)
	require.NoError(t, err)

	// Create a fixed mode pool
	pool := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 1, // Want 1, but have 3 - MUST scale down to 1
		CurrentInstances: 0,
		ReadyInstances:   0,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: appVerID,
			Container: []compute_v1alpha.SandboxSpecContainer{
				{
					Image: "test:latest",
				},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "test-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Create 3 RUNNING sandboxes, all with no activity yet (LastActivity.IsZero())
	// This simulates a deployment where sandboxes just started
	for i := range 3 {
		sb := &compute_v1alpha.Sandbox{
			Status: compute_v1alpha.RUNNING,
			// LastActivity is zero (not set) - simulates fresh sandboxes
			Spec: pool.SandboxSpec,
		}
		_, err := server.Client.Create(ctx, fmt.Sprintf("sb-%d", i), sb,
			entityserver.WithLabels(types.LabelSet("service", pool.Service, "pool", poolID.String())))
		require.NoError(t, err)
	}

	// Run reconciliation
	manager := NewManager(log, server.EAC)
	reconcilePool(t, ctx, server, manager, pool)

	// Verify 2 sandboxes were stopped (scale down from 3 to 1)
	sandboxes := listSandboxesForPool(t, ctx, server, pool)

	// Debug: print what we got
	t.Logf("Found %d sandboxes after scale-down", len(sandboxes))
	for i, sb := range sandboxes {
		t.Logf("  Sandbox %d: ID=%s Status=%s", i, sb.ID, sb.Status)
	}

	// Count RUNNING vs STOPPED
	runningCount := 0
	stoppedCount := 0
	for _, sb := range sandboxes {
		switch sb.Status {
		case compute_v1alpha.RUNNING:
			runningCount++
		case compute_v1alpha.STOPPED:
			stoppedCount++
		case compute_v1alpha.PENDING, compute_v1alpha.NOT_READY, compute_v1alpha.DEAD:
			// Not counted in this assertion.
		}
	}

	// We should have scaled down from 3 to 1 RUNNING
	assert.Equal(t, 1, runningCount, "should have 1 RUNNING sandbox (desired count)")
	// listSandboxesForPool filters STOPPED sandboxes, so we only see RUNNING ones
	assert.Equal(t, 1, len(sandboxes), "should have exactly 1 RUNNING sandbox after scale-down")
}

func TestManagerScaleDownNeverLeasedSandboxes(t *testing.T) {
	now := time.Now()
	type sandboxState struct {
		age          time.Duration
		lastActivity time.Time
		status       compute_v1alpha.SandboxStatus
	}
	for _, tc := range []struct {
		name      string
		mode      string
		sandboxes []sandboxState
		remaining []int
	}{
		{
			name: "retire unused sandbox before recently active and newly created siblings",
			sandboxes: []sandboxState{
				{age: time.Hour, status: compute_v1alpha.RUNNING},
				{age: 2 * time.Hour, lastActivity: now.Add(-time.Second), status: compute_v1alpha.RUNNING},
				{age: time.Second, status: compute_v1alpha.RUNNING},
			},
			remaining: []int{1, 2},
		},
		{
			name: "slow boot receives full idle delay after readiness",
			sandboxes: []sandboxState{
				{age: 4 * time.Minute, lastActivity: now, status: compute_v1alpha.RUNNING},
			},
			remaining: []int{0},
		},
		{
			name: "all unused sandboxes scale to zero",
			sandboxes: []sandboxState{
				{age: time.Hour, status: compute_v1alpha.RUNNING},
				{age: 2 * time.Hour, status: compute_v1alpha.RUNNING},
			},
		},
		{
			name: "pending sandbox is not idle capacity",
			sandboxes: []sandboxState{
				{age: time.Hour, status: compute_v1alpha.PENDING},
			},
			remaining: []int{0},
		},
		{
			name: "fixed mode keeps unused sandboxes",
			mode: "fixed",
			sandboxes: []sandboxState{
				{age: time.Hour, status: compute_v1alpha.RUNNING},
			},
			remaining: []int{0},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			server, cleanup := testutils.NewInMemEntityServer(t)
			defer cleanup()

			mode := tc.mode
			if mode == "" {
				mode = "auto"
			}
			versionID, err := server.Client.Create(ctx, "version", &core_v1alpha.AppVersion{
				Config: core_v1alpha.Config{Services: []core_v1alpha.Services{{
					Name: "web",
					ServiceConcurrency: core_v1alpha.ServiceConcurrency{
						Mode: mode, ScaleDownDelay: "2m", NumInstances: int64(len(tc.sandboxes)),
					},
				}}},
			})
			require.NoError(t, err)
			pool := &compute_v1alpha.SandboxPool{
				Service: "web", DesiredInstances: int64(len(tc.sandboxes)),
				ReferencedByVersions: []entity.Id{versionID},
				SandboxSpec:          compute_v1alpha.SandboxSpec{Version: versionID},
			}
			poolID, err := server.Client.Create(ctx, "pool", pool)
			require.NoError(t, err)
			pool.ID = poolID

			var ids []entity.Id
			for i, state := range tc.sandboxes {
				server.Store.NowFunc = func() time.Time { return now.Add(-state.age) }
				id, err := server.Client.Create(ctx, fmt.Sprintf("sb-%d", i), &compute_v1alpha.Sandbox{
					Status: state.status, LastActivity: state.lastActivity, Spec: pool.SandboxSpec,
				}, entityserver.WithLabels(types.LabelSet("service", pool.Service, "pool", poolID.String())))
				require.NoError(t, err)
				ids = append(ids, id)
			}
			server.Store.NowFunc = nil

			manager := NewManager(testutils.TestLogger(t), server.EAC)
			require.NoError(t, manager.checkAllPoolsForScaleDown(ctx))
			pool = getPool(t, ctx, server, poolID)
			require.Equal(t, int64(len(tc.remaining)), pool.DesiredInstances)
			reconcilePool(t, ctx, server, manager, pool)

			var expected []entity.Id
			for _, i := range tc.remaining {
				expected = append(expected, ids[i])
			}
			var actual []entity.Id
			for _, sb := range listSandboxesForPool(t, ctx, server, pool) {
				actual = append(actual, sb.ID)
			}
			assert.ElementsMatch(t, expected, actual)
		})
	}
}

// TestManagerZeroValuePersistence tests that zero values persist correctly
// when using Patch. This is a regression test for a bug where zero values
// were silently dropped during encoding, preventing scale-to-zero from working.
func TestManagerZeroValuePersistence(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	// Create a pool with non-zero values
	pool := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 5,
		CurrentInstances: 5,
		ReadyInstances:   5,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: entity.Id("ver-1"),
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "test-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Verify initial values persisted
	updatedPool := getPool(t, ctx, server, poolID)
	assert.Equal(t, int64(5), updatedPool.DesiredInstances)
	assert.Equal(t, int64(5), updatedPool.CurrentInstances)
	assert.Equal(t, int64(5), updatedPool.ReadyInstances)

	// Now update each field to 0 using Patch (this is what the bug prevented)
	manager := NewManager(log, server.EAC)

	// Test 1: Update DesiredInstances to 0 via checkPoolForScaleDown
	// Create 5 idle sandboxes so checkPoolForScaleDown will decrement DesiredInstances to 0
	now := time.Now()
	for i := range 5 {
		sb := &compute_v1alpha.Sandbox{
			Status:       compute_v1alpha.RUNNING,
			LastActivity: now.Add(-10 * time.Minute),
			Spec:         pool.SandboxSpec,
		}
		_, err = server.Client.Create(ctx, fmt.Sprintf("sb-%d", i), sb,
			entityserver.WithLabels(types.LabelSet("service", pool.Service, "pool", poolID.String())))
		require.NoError(t, err)
	}

	pool.DesiredInstances = 5
	poolRes, err := server.EAC.Get(ctx, poolID.String())
	require.NoError(t, err)
	err = manager.checkPoolForScaleDown(ctx, pool, poolRes.Entity().Revision(), 1*time.Second, 0)
	require.NoError(t, err)

	updatedPool = getPool(t, ctx, server, poolID)
	assert.Equal(t, int64(0), updatedPool.DesiredInstances, "DesiredInstances=0 should persist")

	// Test 2: Update CurrentInstances and ReadyInstances to 0 via Reconcile
	// Mark all sandboxes as DEAD so they're not counted
	results, err := server.EAC.List(ctx, entity.Ref(entity.EntityKind, compute_v1alpha.KindSandbox))
	require.NoError(t, err)
	for _, ent := range results.Values() {
		_, err := server.EAC.Patch(ctx, []entity.Attr{
			entity.Ref(entity.DBId, ent.Entity().Id()),
			entity.Ref(compute_v1alpha.SandboxStatusId, compute_v1alpha.SandboxStatusDeadId),
		}, 0)
		require.NoError(t, err)
	}

	// Set DesiredInstances to 0 to prevent creating new sandboxes
	_, err = server.EAC.Patch(ctx, []entity.Attr{
		entity.Ref(entity.DBId, poolID),
		entity.Int64(compute_v1alpha.SandboxPoolDesiredInstancesId, 0),
	}, 0)
	require.NoError(t, err)

	// Reconcile will update CurrentInstances and ReadyInstances to 0
	reconcilePool(t, ctx, server, manager, pool)

	updatedPool = getPool(t, ctx, server, poolID)
	assert.Equal(t, int64(0), updatedPool.CurrentInstances, "CurrentInstances=0 should persist")
	assert.Equal(t, int64(0), updatedPool.ReadyInstances, "ReadyInstances=0 should persist")
}

// Helper functions

func listSandboxesForPool(t *testing.T, ctx context.Context, server *testutils.InMemEntityServer, pool *compute_v1alpha.SandboxPool) []*compute_v1alpha.Sandbox {
	results, err := server.EAC.List(ctx, entity.Ref(entity.EntityKind, compute_v1alpha.KindSandbox))
	require.NoError(t, err)

	var sandboxes []*compute_v1alpha.Sandbox

	for _, ent := range results.Values() {
		var sb compute_v1alpha.Sandbox
		sb.Decode(ent.Entity())

		var md core_v1alpha.Metadata
		md.Decode(ent.Entity())

		// Filter by pool label (authoritative for pool membership)
		poolLabel := getLabel(md.Labels, "pool")
		if poolLabel != pool.ID.String() {
			continue
		}

		serviceLabel := getLabel(md.Labels, "service")
		if serviceLabel != pool.Service {
			continue
		}

		// Exclude STOPPED sandboxes (they're being retired)
		if sb.Status == compute_v1alpha.STOPPED {
			continue
		}

		sandboxes = append(sandboxes, &sb)
	}

	return sandboxes
}

func getPool(t *testing.T, ctx context.Context, server *testutils.InMemEntityServer, poolID entity.Id) *compute_v1alpha.SandboxPool {
	resp, err := server.EAC.Get(ctx, poolID.String())
	require.NoError(t, err)

	var pool compute_v1alpha.SandboxPool
	pool.Decode(resp.Entity().Entity())

	return &pool
}

func getEntityLabels(t *testing.T, ctx context.Context, server *testutils.InMemEntityServer, id entity.Id) types.Labels {
	resp, err := server.EAC.Get(ctx, id.String())
	require.NoError(t, err)

	var md core_v1alpha.Metadata
	md.Decode(resp.Entity().Entity())
	return md.Labels
}

func getLabel(labels types.Labels, key string) string {
	val, _ := labels.Get(key)
	return val
}

// reconcilePool is a test helper that processes a pool through the real controller framework.
// It creates a ReconcileController and calls ProcessEvent, which runs the exact same code
// path as production: handler invocation, diff calculation, and Patch application.
func reconcilePool(t *testing.T, ctx context.Context, server *testutils.InMemEntityServer, manager *Manager, pool *compute_v1alpha.SandboxPool) {
	t.Helper()

	// Create a real ReconcileController - this gives us the exact production code path
	rc := controller.NewReconcileController(
		"test-sandboxpool",
		testutils.TestLogger(t),
		entity.Ref(entity.EntityKind, compute_v1alpha.KindSandboxPool),
		server.EAC,
		controller.AdaptReconcileController[compute_v1alpha.SandboxPool](manager),
		0, // resync period (not used for ProcessEvent)
		1, // workers (not used for ProcessEvent)
	)

	// Fetch current entity state
	resp, err := server.EAC.Get(ctx, pool.ID.String())
	require.NoError(t, err)

	// Create an event like the controller framework would
	event := controller.Event{
		Type:   controller.EventUpdated,
		Id:     pool.ID,
		Entity: resp.Entity().Entity(),
	}

	// ProcessEventForTest runs processItem + applyUpdates - the exact production code path
	err = rc.ProcessEventForTest(ctx, event)
	require.NoError(t, err)
}

// TestCleanupEmptyPools tests that pools with desired_instances=0,
// no sandboxes, and not updated in over an hour are deleted
func TestCleanupEmptyPools(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	// Create AppVersion
	appVer := &core_v1alpha.AppVersion{
		App:     entity.Id("app-1"),
		Version: "v1",
		Config: core_v1alpha.Config{
			Services: []core_v1alpha.Services{
				{
					Name: "web",
					ServiceConcurrency: core_v1alpha.ServiceConcurrency{
						Mode:                "auto",
						RequestsPerInstance: 10,
					},
				},
			},
		},
	}
	appVerID, err := server.Client.Create(ctx, "app-ver-1", appVer)
	require.NoError(t, err)

	// Create an empty pool with desired_instances=0
	pool := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 0,
		CurrentInstances: 0,
		ReadyInstances:   0,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: appVerID,
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "old-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	manager := NewManager(log, server.EAC)

	// Since we can't easily backdate entities in tests, verify the method
	// doesn't error and doesn't delete fresh pools (too new)
	err = manager.cleanupEmptyPools(ctx)
	require.NoError(t, err)

	// Pool should still exist (too new to clean up)
	_, err = server.EAC.Get(ctx, poolID.String())
	require.NoError(t, err, "pool should not be deleted when too new")

	// Note: Full test of age-based deletion would require time travel or mock clock
	// The important behavior (not deleting fresh pools) is covered here
}

// TestCleanupEmptyPoolsWithSandboxes tests that pools with sandboxes
// are not deleted even if desired_instances=0 and old
func TestCleanupEmptyPoolsWithSandboxes(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	// Create AppVersion
	appVer := &core_v1alpha.AppVersion{
		App:     entity.Id("app-1"),
		Version: "v1",
		Config: core_v1alpha.Config{
			Services: []core_v1alpha.Services{
				{
					Name: "web",
					ServiceConcurrency: core_v1alpha.ServiceConcurrency{
						Mode:                "auto",
						RequestsPerInstance: 10,
					},
				},
			},
		},
	}
	appVerID, err := server.Client.Create(ctx, "app-ver-1", appVer)
	require.NoError(t, err)

	// Create pool with desired_instances=0
	pool := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 0,
		CurrentInstances: 1,
		ReadyInstances:   0,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: appVerID,
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "pool-with-sandboxes", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Create a sandbox for this pool
	sb := &compute_v1alpha.Sandbox{
		Status: compute_v1alpha.STOPPED,
		Spec:   pool.SandboxSpec,
	}
	_, err = server.Client.Create(ctx, "sb-1", sb,
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", poolID.String())))
	require.NoError(t, err)

	// Run cleanup
	manager := NewManager(log, server.EAC)
	err = manager.cleanupEmptyPools(ctx)
	require.NoError(t, err)

	// Pool should still exist (has sandboxes)
	_, err = server.EAC.Get(ctx, poolID.String())
	require.NoError(t, err, "pool with sandboxes should not be deleted")
}

// TestCleanupEmptyPoolsNonZeroDesired tests that pools with
// desired_instances > 0 are never cleaned up
func TestCleanupEmptyPoolsNonZeroDesired(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	// Create AppVersion
	appVer := &core_v1alpha.AppVersion{
		App:     entity.Id("app-1"),
		Version: "v1",
		Config: core_v1alpha.Config{
			Services: []core_v1alpha.Services{
				{
					Name: "web",
					ServiceConcurrency: core_v1alpha.ServiceConcurrency{
						Mode:                "auto",
						RequestsPerInstance: 10,
					},
				},
			},
		},
	}
	appVerID, err := server.Client.Create(ctx, "app-ver-1", appVer)
	require.NoError(t, err)

	// Create pool with desired_instances > 0
	pool := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 2,
		CurrentInstances: 0,
		ReadyInstances:   0,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: appVerID,
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "active-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Run cleanup
	manager := NewManager(log, server.EAC)
	err = manager.cleanupEmptyPools(ctx)
	require.NoError(t, err)

	// Pool should still exist (desired > 0)
	_, err = server.EAC.Get(ctx, poolID.String())
	require.NoError(t, err, "pool with desired_instances > 0 should not be deleted")
}

// TestCleanupEmptyPoolsReferencedByActiveVersion tests that pools are not deleted
// when they're still referenced by an app's active version, even if empty and old.
// This is a regression test for a bug where empty pools at scale-to-zero were
// deleted prematurely, causing the activator to have stale references.
func TestCleanupEmptyPoolsReferencedByActiveVersion(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	// Create an App first
	app := &core_v1alpha.App{
		Project: entity.Id("project-1"),
	}
	appID, err := server.Client.Create(ctx, "test-app", app)
	require.NoError(t, err)

	// Create AppVersion referencing the app
	appVer := &core_v1alpha.AppVersion{
		App:     appID,
		Version: "v1",
		Config: core_v1alpha.Config{
			Services: []core_v1alpha.Services{
				{
					Name: "web",
					ServiceConcurrency: core_v1alpha.ServiceConcurrency{
						Mode:                "auto",
						RequestsPerInstance: 10,
					},
				},
			},
		},
	}
	appVerID, err := server.Client.Create(ctx, "app-ver-1", appVer)
	require.NoError(t, err)

	// Update app's active_version to point to this version
	app.ID = appID
	app.ActiveVersion = appVerID
	err = server.Client.Update(ctx, app)
	require.NoError(t, err)

	// Create an empty pool with desired_instances=0 that references the version
	pool := &compute_v1alpha.SandboxPool{
		App:                  appID,
		Service:              "web",
		DesiredInstances:     0,
		CurrentInstances:     0,
		ReadyInstances:       0,
		ReferencedByVersions: []entity.Id{appVerID},
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: appVerID,
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "active-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	manager := NewManager(log, server.EAC)

	// Test the helper function directly
	isReferenced := manager.isPoolReferencedByCurrentVersion(ctx, pool)
	require.True(t, isReferenced, "Pool should be recognized as referenced by active version")

	// Cleanup should preserve this pool even if it were old enough
	// (Note: we can't easily backdate in tests, but the check happens before age check)
	err = manager.cleanupEmptyPools(ctx)
	require.NoError(t, err)

	// Pool should still exist
	_, err = server.EAC.Get(ctx, poolID.String())
	require.NoError(t, err, "pool referenced by active version should not be deleted")
}

// TestCheckForStalePendingSandboxes tests that PENDING sandboxes older than
// PendingSandboxTimeout are marked STOPPED, while fresh PENDING and RUNNING
// sandboxes are left alone.
func TestCheckForStalePendingSandboxes(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	pool := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 3,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: entity.Id("ver-1"),
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "test-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Create a stale PENDING sandbox whose start began 6 minutes ago
	// Set NowFunc to 6 minutes ago, create the sandbox, then reset
	staleTime := time.Now().Add(-6 * time.Minute)
	server.Store.NowFunc = func() time.Time { return staleTime }

	staleSb := &compute_v1alpha.Sandbox{
		Status:        compute_v1alpha.PENDING,
		Spec:          pool.SandboxSpec,
		BootStartedAt: staleTime,
	}
	staleSbID, err := server.Client.Create(ctx, "stale-sb", staleSb,
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", poolID.String())))
	require.NoError(t, err)

	// Create a fresh PENDING sandbox (1 minute old)
	freshTime := time.Now().Add(-1 * time.Minute)
	server.Store.NowFunc = func() time.Time { return freshTime }

	freshSb := &compute_v1alpha.Sandbox{
		Status: compute_v1alpha.PENDING,
		Spec:   pool.SandboxSpec,
	}
	freshSbID, err := server.Client.Create(ctx, "fresh-sb", freshSb,
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", poolID.String())))
	require.NoError(t, err)

	// Create a RUNNING sandbox (10 minutes old — should not be affected)
	oldRunningTime := time.Now().Add(-10 * time.Minute)
	server.Store.NowFunc = func() time.Time { return oldRunningTime }

	runningSb := &compute_v1alpha.Sandbox{
		Status: compute_v1alpha.RUNNING,
		Spec:   pool.SandboxSpec,
	}
	runningSbID, err := server.Client.Create(ctx, "running-sb", runningSb,
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", poolID.String())))
	require.NoError(t, err)

	// Reset NowFunc to real time
	server.Store.NowFunc = nil

	// Run the stale pending check
	manager := NewManager(log, server.EAC)
	err = manager.checkForStalePendingSandboxes(ctx)
	require.NoError(t, err)

	// Verify the stale PENDING sandbox was marked STOPPED
	getSandbox := func(id entity.Id) *compute_v1alpha.Sandbox {
		t.Helper()
		resp, err := server.EAC.Get(ctx, id.String())
		require.NoError(t, err)
		var sb compute_v1alpha.Sandbox
		sb.Decode(resp.Entity().Entity())
		return &sb
	}

	staleSbAfter := getSandbox(staleSbID)
	assert.Equal(t, compute_v1alpha.STOPPED, staleSbAfter.Status,
		"stale PENDING sandbox should be marked STOPPED")

	freshSbAfter := getSandbox(freshSbID)
	assert.Equal(t, compute_v1alpha.PENDING, freshSbAfter.Status,
		"fresh PENDING sandbox should remain PENDING")

	runningSbAfter := getSandbox(runningSbID)
	assert.Equal(t, compute_v1alpha.RUNNING, runningSbAfter.Status,
		"RUNNING sandbox should remain RUNNING")
}

func TestStalePendingDoesNotOverwriteRunning(t *testing.T) {
	ctx := context.Background()
	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()
	server.Store.NowFunc = func() time.Time { return time.Now().Add(-6 * time.Minute) }
	id, err := server.Client.Create(ctx, "pending", &compute_v1alpha.Sandbox{Status: compute_v1alpha.PENDING})
	require.NoError(t, err)
	server.Store.NowFunc = nil

	// The monitor's snapshot predates a successful setRunning patch.
	stale, err := server.EAC.Get(ctx, id.String())
	require.NoError(t, err)
	_, err = server.EAC.Patch(ctx, entity.New(entity.DBId, id,
		(&compute_v1alpha.Sandbox{Status: compute_v1alpha.RUNNING, StartupOutcome: compute_v1alpha.STARTUP_RUNNING}).Encode).Attrs(), stale.Entity().Revision())
	require.NoError(t, err)

	manager := NewManager(testutils.TestLogger(t), server.EAC)
	manager.retireStalePending(ctx, stale.Entity())
	resp, err := server.EAC.Get(ctx, id.String())
	require.NoError(t, err)
	var sb compute_v1alpha.Sandbox
	sb.Decode(resp.Entity().Entity())
	assert.Equal(t, compute_v1alpha.RUNNING, sb.Status)
	assert.Equal(t, compute_v1alpha.STARTUP_RUNNING, sb.StartupOutcome)
}

// TestStalePendingCountsFromBootStart tests that time spent waiting for a
// runner doesn't count toward the start timeout, while a sandbox no runner
// picks up is still retired after QueuedSandboxTimeout.
func TestStalePendingCountsFromBootStart(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	now := time.Now()
	create := func(name string, age time.Duration, bootStartedAt time.Time) entity.Id {
		t.Helper()
		createdAt := now.Add(-age)
		server.Store.NowFunc = func() time.Time { return createdAt }
		defer func() { server.Store.NowFunc = nil }()
		id, err := server.Client.Create(ctx, name, &compute_v1alpha.Sandbox{
			Status:        compute_v1alpha.PENDING,
			BootStartedAt: bootStartedAt,
		})
		require.NoError(t, err)
		return id
	}

	queued := create("queued-6m", 6*time.Minute, time.Time{})
	startedLate := create("queued-20m-started-1m", 20*time.Minute, now.Add(-time.Minute))
	hung := create("queued-20m-started-6m", 20*time.Minute, now.Add(-6*time.Minute))
	abandoned := create("queued-31m", 31*time.Minute, time.Time{})

	manager := NewManager(log, server.EAC)
	require.NoError(t, manager.checkForStalePendingSandboxes(ctx))

	status := func(id entity.Id) compute_v1alpha.SandboxStatus {
		t.Helper()
		resp, err := server.EAC.Get(ctx, id.String())
		require.NoError(t, err)
		var sb compute_v1alpha.Sandbox
		sb.Decode(resp.Entity().Entity())
		return sb.Status
	}

	assert.Equal(t, compute_v1alpha.PENDING, status(queued),
		"a sandbox still waiting for a runner is not a hung start")
	assert.Equal(t, compute_v1alpha.PENDING, status(startedLate),
		"the start timeout runs from boot start, not creation")
	assert.Equal(t, compute_v1alpha.STOPPED, status(hung),
		"a start running past PendingSandboxTimeout is retired")
	assert.Equal(t, compute_v1alpha.STOPPED, status(abandoned),
		"a sandbox no runner picks up is retired after QueuedSandboxTimeout")
}

// TestStalePendingSandboxUnblocksPoolCapacity tests that marking a stale
// PENDING sandbox as STOPPED frees pool capacity, allowing the pool to
// create a replacement sandbox on the next reconcile.
func TestStalePendingSandboxUnblocksPoolCapacity(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	pool := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 1,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: entity.Id("ver-1"),
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "test-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Create a stuck PENDING sandbox whose start began 6 minutes ago
	staleTime := time.Now().Add(-6 * time.Minute)
	server.Store.NowFunc = func() time.Time { return staleTime }

	stuckSb := &compute_v1alpha.Sandbox{
		Status:        compute_v1alpha.PENDING,
		Spec:          pool.SandboxSpec,
		BootStartedAt: staleTime,
	}
	_, err = server.Client.Create(ctx, "stuck-sb", stuckSb,
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", poolID.String(), "instance", "0")))
	require.NoError(t, err)

	server.Store.NowFunc = nil

	manager := NewManager(log, server.EAC)

	// Reconcile: the stuck PENDING sandbox counts as actual=1, desired=1,
	// so no new sandbox is created
	reconcilePool(t, ctx, server, manager, pool)

	updatedPool := getPool(t, ctx, server, poolID)
	assert.Equal(t, int64(1), updatedPool.CurrentInstances,
		"stuck PENDING sandbox should count as current")

	// Run stale pending cleanup — marks the stuck sandbox STOPPED
	err = manager.checkForStalePendingSandboxes(ctx)
	require.NoError(t, err)

	// Reconcile again: STOPPED sandbox no longer counts as actual,
	// so pool creates a replacement
	reconcilePool(t, ctx, server, manager, pool)

	updatedPool = getPool(t, ctx, server, poolID)
	assert.Equal(t, int64(1), updatedPool.CurrentInstances,
		"pool should have created a replacement sandbox")

	// Verify: there should be 1 PENDING (new replacement) sandbox in the pool
	// listSandboxesForPool excludes STOPPED, so we only see active ones
	sandboxes := listSandboxesForPool(t, ctx, server, pool)
	assert.Equal(t, 1, len(sandboxes),
		"pool should have exactly 1 active sandbox after cleanup and reconcile")
	assert.Equal(t, compute_v1alpha.PENDING, sandboxes[0].Status,
		"replacement sandbox should be PENDING")
}

// TestCleanupEmptyPoolsNotReferencedByActiveVersion tests that pools ARE deleted
// when they're not referenced by any app's active version.
func TestCleanupEmptyPoolsNotReferencedByActiveVersion(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	// Create an App
	app := &core_v1alpha.App{
		Project: entity.Id("project-1"),
	}
	appID, err := server.Client.Create(ctx, "test-app", app)
	require.NoError(t, err)

	// Create an OLD AppVersion (will not be the active version)
	oldAppVer := &core_v1alpha.AppVersion{
		App:     appID,
		Version: "v1",
		Config: core_v1alpha.Config{
			Services: []core_v1alpha.Services{
				{
					Name: "web",
					ServiceConcurrency: core_v1alpha.ServiceConcurrency{
						Mode:                "auto",
						RequestsPerInstance: 10,
					},
				},
			},
		},
	}
	oldAppVerID, err := server.Client.Create(ctx, "old-app-ver", oldAppVer)
	require.NoError(t, err)

	// Create a NEW AppVersion that will be the active version
	newAppVer := &core_v1alpha.AppVersion{
		App:     appID,
		Version: "v2",
		Config: core_v1alpha.Config{
			Services: []core_v1alpha.Services{
				{
					Name: "web",
					ServiceConcurrency: core_v1alpha.ServiceConcurrency{
						Mode:                "auto",
						RequestsPerInstance: 10,
					},
				},
			},
		},
	}
	newAppVerID, err := server.Client.Create(ctx, "new-app-ver", newAppVer)
	require.NoError(t, err)

	// Set app's active_version to the NEW version
	app.ID = appID
	app.ActiveVersion = newAppVerID
	err = server.Client.Update(ctx, app)
	require.NoError(t, err)

	// Create an empty pool that only references the OLD version
	pool := &compute_v1alpha.SandboxPool{
		App:                  appID,
		Service:              "web",
		DesiredInstances:     0,
		CurrentInstances:     0,
		ReadyInstances:       0,
		ReferencedByVersions: []entity.Id{oldAppVerID}, // Only old version, not active
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: oldAppVerID,
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "old-version-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	manager := NewManager(log, server.EAC)

	// Test the helper function directly - should NOT be referenced by active
	isReferenced := manager.isPoolReferencedByCurrentVersion(ctx, pool)
	require.False(t, isReferenced, "Pool should NOT be recognized as referenced by active version")
}

// TestManagerPoolReuse_NoOrphanedSandboxes verifies that after a pool's
// SandboxSpec.Version is updated (pool reuse during deploy), existing sandboxes
// with the old version are still found by listSandboxes via pool label.
func TestManagerPoolReuse_NoOrphanedSandboxes(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	// Create pool with version 1
	pool := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 1,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: entity.Id("ver-1"),
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:v1"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "test-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Create a RUNNING sandbox with ver-1 and the correct pool label
	sb := &compute_v1alpha.Sandbox{
		Status: compute_v1alpha.RUNNING,
		Spec: compute_v1alpha.SandboxSpec{
			Version: entity.Id("ver-1"),
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:v1"},
			},
		},
	}
	_, err = server.Client.Create(ctx, "sb-v1", sb,
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", poolID.String(), "instance", "0")))
	require.NoError(t, err)

	// Simulate pool reuse: update SandboxSpec.Version to ver-2 in the store,
	// matching what the deployment launcher does during pool reuse.
	pool.SandboxSpec.Version = entity.Id("ver-2")
	_, err = server.EAC.Patch(ctx, entity.New(
		entity.DBId, poolID,
		(&compute_v1alpha.SandboxPool{
			SandboxSpec: pool.SandboxSpec,
		}).Encode,
	).Attrs(), 0)
	require.NoError(t, err)

	// Reconcile — pool should still see the ver-1 sandbox via pool label
	manager := NewManager(log, server.EAC)
	reconcilePool(t, ctx, server, manager, pool)

	// Pool has desired=1, and the old sandbox counts as actual=1, so no new sandbox created
	sandboxes := listSandboxesForPool(t, ctx, server, pool)
	assert.Equal(t, 1, len(sandboxes), "existing sandbox should still be visible after version update")
	assert.Equal(t, entity.Id("ver-1"), sandboxes[0].Spec.Version, "original sandbox should be the one found")

	// Verify pool status reflects the existing sandbox
	updatedPool := getPool(t, ctx, server, poolID)
	assert.Equal(t, int64(1), updatedPool.CurrentInstances, "pool should count old-version sandbox")
	assert.Equal(t, int64(1), updatedPool.ReadyInstances, "old-version sandbox is RUNNING and ready")
}

// TestCooldownKeepsAddonPoolDesired tests that crash cooldown scales an app
// pool left behind by a deploy to zero, but leaves an addon pool's desired
// count alone. Addon pools have no version and nothing would scale them back.
func TestCooldownKeepsAddonPoolDesired(t *testing.T) {
	ctx := context.Background()
	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()
	manager := NewManager(testutils.TestLogger(t), server.EAC)

	reconcileInCooldown := func(name string, version entity.Id, desired int64) *compute_v1alpha.SandboxPool {
		t.Helper()
		pool := &compute_v1alpha.SandboxPool{
			DesiredInstances:      desired,
			ConsecutiveCrashCount: 1,
			CooldownUntil:         time.Now().Add(time.Minute),
			SandboxSpec:           compute_v1alpha.SandboxSpec{Version: version},
		}
		id, err := server.Client.Create(ctx, name, pool)
		require.NoError(t, err)
		pool.ID = id
		require.NoError(t, manager.Reconcile(ctx, pool, nil))
		return pool
	}

	assert.Equal(t, int64(1), reconcileInCooldown("addon", "", 1).DesiredInstances,
		"an addon pool keeps its desired count through cooldown")
	assert.Equal(t, int64(0), reconcileInCooldown("rotated-out", "", 0).DesiredInstances,
		"an addon pool scaled to zero on purpose stays there")
	assert.Equal(t, int64(0), reconcileInCooldown("orphaned", "ver-1", 1).DesiredInstances,
		"an app pool no version references still scales to zero")
}

// TestManagerDecommissionedPool_NoCrashDetection verifies that DEAD sandboxes
// in a decommissioned pool (desired=0, no references) don't trigger crash detection.
func TestManagerDecommissionedPool_NoCrashDetection(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	// Create a decommissioned pool (desired=0, no references)
	pool := &compute_v1alpha.SandboxPool{
		Service:              "web",
		DesiredInstances:     0,
		ReferencedByVersions: nil, // No references — fully decommissioned
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: entity.Id("ver-1"),
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "test-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Create a DEAD sandbox that lived only 20 seconds (would normally trigger crash detection)
	shortLivedTime := time.Now().Add(-30 * time.Second)
	server.Store.NowFunc = func() time.Time { return shortLivedTime }

	deadSb := &compute_v1alpha.Sandbox{
		Status: compute_v1alpha.DEAD,
		Spec:   pool.SandboxSpec,
	}
	deadSbID, err := server.Client.Create(ctx, "dead-sb", deadSb,
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", poolID.String())))
	require.NoError(t, err)

	// Patch to update updatedAt, simulating the sandbox dying 20s after creation
	diedTime := shortLivedTime.Add(20 * time.Second)
	server.Store.NowFunc = func() time.Time { return diedTime }

	_, err = server.EAC.Patch(ctx, entity.New(
		entity.DBId, deadSbID,
		(&compute_v1alpha.Sandbox{
			Status: compute_v1alpha.DEAD,
		}).Encode,
	).Attrs(), 0)
	require.NoError(t, err)

	server.Store.NowFunc = nil

	// Reconcile the decommissioned pool
	manager := NewManager(log, server.EAC)
	reconcilePool(t, ctx, server, manager, pool)

	// Pool should NOT have entered crash cooldown
	updatedPool := getPool(t, ctx, server, poolID)
	assert.Equal(t, int64(0), updatedPool.ConsecutiveCrashCount,
		"decommissioned pool should not detect crashes")
	assert.True(t, updatedPool.CooldownUntil.IsZero(),
		"decommissioned pool should not enter cooldown")
}

// TestManagerDisabledApp_NoCrashCooldown verifies that a disabled app's pool,
// whose config still asks for instances, is held at zero rather than revived
// by crash cooldown.
func TestManagerDisabledApp_NoCrashCooldown(t *testing.T) {
	ctx := context.Background()
	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	appID, err := server.Client.Create(ctx, "disabled-app", &core_v1alpha.App{Disabled: core_v1alpha.Disabled{At: time.Now()}})
	require.NoError(t, err)

	pool := &compute_v1alpha.SandboxPool{
		App:                   appID,
		Service:               "worker",
		DesiredInstances:      0,
		ReferencedByVersions:  []entity.Id{"ver-1"},
		ConsecutiveCrashCount: 2,
		CooldownUntil:         time.Now().Add(5 * time.Minute),
		SandboxSpec:           compute_v1alpha.SandboxSpec{Version: "ver-1"},
	}
	poolID, err := server.Client.Create(ctx, "disabled-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	reconcilePool(t, ctx, server, NewManager(testutils.TestLogger(t), server.EAC), pool)

	updated := getPool(t, ctx, server, poolID)
	assert.Equal(t, int64(0), updated.DesiredInstances, "cooldown must not revive a disabled app")
	assert.Equal(t, int64(0), updated.ConsecutiveCrashCount)
	assert.True(t, updated.CooldownUntil.IsZero())
}

// TestManagerCrashResetDoesNotRecount verifies that after crash state is reset
// (e.g. by a deploy), old DEAD sandboxes are not re-counted as new crashes.
// This is a regression test for MIR-956.
func TestManagerCrashResetDoesNotRecount(t *testing.T) {
	ctx := context.Background()
	log := testutils.TestLogger(t)

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	pool := &compute_v1alpha.SandboxPool{
		Service:              "web",
		DesiredInstances:     1,
		ReferencedByVersions: []entity.Id{entity.Id("ver-1")},
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version: entity.Id("ver-1"),
			Container: []compute_v1alpha.SandboxSpecContainer{
				{Image: "test:latest"},
			},
		},
	}

	poolID, err := server.Client.Create(ctx, "test-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	// Create 3 DEAD sandboxes that crashed quickly (lifetime < 60s).
	// These represent sandboxes from a previous version that crash-looped.
	crashTime := time.Now().Add(-5 * time.Minute)
	for i := range 3 {
		createdAt := crashTime.Add(time.Duration(i) * 30 * time.Second)
		server.Store.NowFunc = func() time.Time { return createdAt }

		deadSb := &compute_v1alpha.Sandbox{
			Status: compute_v1alpha.DEAD,
			Spec:   pool.SandboxSpec,
		}
		deadSbID, err := server.Client.Create(ctx, fmt.Sprintf("dead-sb-%d", i), deadSb,
			entityserver.WithLabels(types.LabelSet("service", "web", "pool", poolID.String())))
		require.NoError(t, err)

		// Patch to simulate dying 10s after creation
		diedAt := createdAt.Add(10 * time.Second)
		server.Store.NowFunc = func() time.Time { return diedAt }
		_, err = server.EAC.Patch(ctx, entity.New(
			entity.DBId, deadSbID,
			(&compute_v1alpha.Sandbox{Status: compute_v1alpha.DEAD}).Encode,
		).Attrs(), 0)
		require.NoError(t, err)
	}

	// Simulate the state after a deploy resets crash fields:
	// ConsecutiveCrashCount=0 and CooldownUntil=zero, but LastCrashTime
	// preserved as a high water mark so old dead sandboxes aren't re-counted.
	server.Store.NowFunc = nil
	lastCrashTime := crashTime.Add(2*30*time.Second + 10*time.Second) // after the last dead sandbox died
	_, err = server.EAC.Patch(ctx, entity.New(
		entity.DBId, poolID,
		(&compute_v1alpha.SandboxPool{
			ConsecutiveCrashCount: 0,
			LastCrashTime:         lastCrashTime,
			CooldownUntil:         time.Time{},
		}).Encode,
	).Attrs(), 0)
	require.NoError(t, err)

	// Create a new RUNNING sandbox (the healthy one from the new deploy)
	runningSb := &compute_v1alpha.Sandbox{
		Status: compute_v1alpha.RUNNING,
		Spec:   pool.SandboxSpec,
	}
	_, err = server.Client.Create(ctx, "running-sb", runningSb,
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", poolID.String())))
	require.NoError(t, err)

	// Reconcile — old DEAD sandboxes must not be re-counted
	manager := NewManager(log, server.EAC)
	reconcilePool(t, ctx, server, manager, pool)

	updatedPool := getPool(t, ctx, server, poolID)
	assert.Equal(t, int64(0), updatedPool.ConsecutiveCrashCount,
		"crash count should remain 0 after reset — old dead sandboxes must not be re-counted")
	assert.True(t, updatedPool.CooldownUntil.IsZero(),
		"pool should not re-enter cooldown from old dead sandboxes")
}

func TestRetiredSandboxDoesNotPoisonReusedPool(t *testing.T) {
	ctx := context.Background()
	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()
	pool := &compute_v1alpha.SandboxPool{
		Service: "web", DesiredInstances: 0,
		SandboxSpec: compute_v1alpha.SandboxSpec{Version: "preview"},
	}
	poolID, err := server.Client.Create(ctx, "pool", pool)
	require.NoError(t, err)
	pool.ID = poolID
	manager := NewManager(testutils.TestLogger(t), server.EAC)
	created := time.Now().Add(-57 * time.Second)
	server.Store.NowFunc = func() time.Time { return created }
	sb := &compute_v1alpha.Sandbox{Status: compute_v1alpha.RUNNING, StartupOutcome: compute_v1alpha.STARTUP_RUNNING, Spec: pool.SandboxSpec}
	id, err := server.Client.Create(ctx, "preview", sb,
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", pool.ID.String())))
	require.NoError(t, err)
	sb.ID = id
	server.Store.NowFunc = nil
	require.NoError(t, manager.scaleDown(ctx, pool, []*sandboxWithMeta{{sandbox: sb}}, 1))
	resp, err := server.EAC.Get(ctx, id.String())
	require.NoError(t, err)
	var stopped compute_v1alpha.Sandbox
	stopped.Decode(resp.Entity().Entity())
	require.False(t, stopped.StopRequestedAt.IsZero())
	_, err = server.EAC.Patch(ctx, entity.New(entity.DBId, id,
		(&compute_v1alpha.Sandbox{Status: compute_v1alpha.DEAD, Exit: compute_v1alpha.Exit{Code: 2, At: time.Now()}}).Encode).Attrs(), 0)
	require.NoError(t, err)

	// Even if the pool is immediately reused, the retired preview is not a crash.
	pool.SandboxSpec.Version = "production"
	pool.DesiredInstances = 1
	pool.ReferencedByVersions = []entity.Id{"production"}
	require.NoError(t, server.Client.Update(ctx, pool))
	_, err = server.Client.Create(ctx, "production", &compute_v1alpha.Sandbox{Status: compute_v1alpha.RUNNING, Spec: pool.SandboxSpec},
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", pool.ID.String())))
	require.NoError(t, err)
	reconcilePool(t, ctx, server, manager, pool)
	updated := getPool(t, ctx, server, pool.ID)
	assert.Zero(t, updated.ConsecutiveCrashCount)
	assert.True(t, updated.CooldownUntil.IsZero())
	assert.Equal(t, int64(1), updated.ReadyInstances)
}

func TestScaleDownDoesNotHideConcurrentExit(t *testing.T) {
	ctx := context.Background()
	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()
	sb := &compute_v1alpha.Sandbox{Status: compute_v1alpha.RUNNING}
	id, err := server.Client.Create(ctx, "sandbox", sb)
	require.NoError(t, err)
	sb.ID = id
	_, err = server.EAC.Patch(ctx, entity.New(entity.DBId, id,
		(&compute_v1alpha.Sandbox{Status: compute_v1alpha.STOPPED, Exit: compute_v1alpha.Exit{Code: 2, At: time.Now()}}).Encode).Attrs(), 0)
	require.NoError(t, err)
	manager := NewManager(testutils.TestLogger(t), server.EAC)
	require.NoError(t, manager.scaleDown(ctx, &compute_v1alpha.SandboxPool{}, []*sandboxWithMeta{{sandbox: sb}}, 1))
	resp, err := server.EAC.Get(ctx, id.String())
	require.NoError(t, err)
	var got compute_v1alpha.Sandbox
	got.Decode(resp.Entity().Entity())
	assert.True(t, got.StopRequestedAt.IsZero())
	assert.Equal(t, int64(2), got.Exit.Code)
}

func TestCountStartupFailures(t *testing.T) {
	now := time.Now()
	manager := &Manager{}
	sandboxes := []*sandboxWithMeta{
		{sandbox: &compute_v1alpha.Sandbox{ID: "first", Status: compute_v1alpha.DEAD, StartupOutcome: compute_v1alpha.STARTUP_FAILED}, createdAt: now.Add(-6 * time.Minute), updatedAt: now.Add(-40 * time.Second)},
		{sandbox: &compute_v1alpha.Sandbox{ID: "healthy", Status: compute_v1alpha.DEAD, StartupOutcome: compute_v1alpha.STARTUP_RUNNING}, createdAt: now.Add(-time.Hour), updatedAt: now.Add(-30 * time.Second)},
		{sandbox: &compute_v1alpha.Sandbox{ID: "fast-healthy", Status: compute_v1alpha.DEAD, StartupOutcome: compute_v1alpha.STARTUP_RUNNING}, createdAt: now.Add(-20 * time.Second), updatedAt: now.Add(-10 * time.Second)},
		{sandbox: &compute_v1alpha.Sandbox{ID: "legacy", Status: compute_v1alpha.DEAD}, createdAt: now.Add(-25 * time.Second), updatedAt: now.Add(-15 * time.Second)},
		{sandbox: &compute_v1alpha.Sandbox{ID: "old-legacy", Status: compute_v1alpha.DEAD}, createdAt: now.Add(-6 * time.Minute), updatedAt: now.Add(-time.Minute)},
		{sandbox: &compute_v1alpha.Sandbox{ID: "old-failure", Status: compute_v1alpha.DEAD, StartupOutcome: compute_v1alpha.STARTUP_FAILED}, createdAt: now.Add(-10 * time.Minute), updatedAt: now.Add(-2 * time.Minute)},
		{sandbox: &compute_v1alpha.Sandbox{ID: "stopped", Status: compute_v1alpha.DEAD, StartupOutcome: compute_v1alpha.STARTUP_RUNNING, StopRequestedAt: now.Add(time.Hour), Exit: compute_v1alpha.Exit{Code: 2, At: now}}, createdAt: now.Add(-57 * time.Second), updatedAt: now},
		{sandbox: &compute_v1alpha.Sandbox{ID: "zero-exit", Status: compute_v1alpha.DEAD, StartupOutcome: compute_v1alpha.STARTUP_RUNNING, Exit: compute_v1alpha.Exit{Code: 0, At: now}}, createdAt: now.Add(-59 * time.Second), updatedAt: now.Add(-5 * time.Second)},
		{sandbox: &compute_v1alpha.Sandbox{ID: "boundary", Status: compute_v1alpha.DEAD, StartupOutcome: compute_v1alpha.STARTUP_RUNNING}, createdAt: now.Add(-61 * time.Second), updatedAt: now.Add(-time.Second)},
	}
	pool := &compute_v1alpha.SandboxPool{LastCrashTime: now.Add(-90 * time.Second)}
	count, latest := manager.countStartupFailures(sandboxes, pool)
	assert.Equal(t, int64(4), count,
		"long pre-running failure and quick crashes count, but long-running and previously counted failures do not")
	assert.Equal(t, now.Add(-5*time.Second), latest, "use the newest counted update, not time.Now or the newest retired exit")
	pool.LastCrashTime = latest
	count, _ = manager.countStartupFailures(sandboxes, pool)
	assert.Zero(t, count, "reconciliation must not count the same DEAD sandboxes again")
}

func TestPartialNodeLossKeepsPoolDesiredDuringCooldown(t *testing.T) {
	ctx := context.Background()
	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()
	pool := &compute_v1alpha.SandboxPool{
		Service: "web", DesiredInstances: 5,
		ReferencedByVersions: []entity.Id{"ver-1"},
		SandboxSpec:          compute_v1alpha.SandboxSpec{Version: "ver-1"},
	}
	id, err := server.Client.Create(ctx, "pool", pool)
	require.NoError(t, err)
	pool.ID = id
	for i := range 4 {
		_, err = server.Client.Create(ctx, fmt.Sprintf("healthy-%d", i),
			&compute_v1alpha.Sandbox{Status: compute_v1alpha.RUNNING, Spec: pool.SandboxSpec},
			entityserver.WithLabels(types.LabelSet("service", "web", "pool", id.String())))
		require.NoError(t, err)
	}
	server.Store.NowFunc = func() time.Time { return time.Now().Add(-6 * time.Minute) }
	failedID, err := server.Client.Create(ctx, "lost-node",
		&compute_v1alpha.Sandbox{Status: compute_v1alpha.PENDING, Spec: pool.SandboxSpec},
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", id.String())))
	require.NoError(t, err)
	server.Store.NowFunc = nil
	_, err = server.EAC.Patch(ctx, entity.New(entity.DBId, failedID,
		(&compute_v1alpha.Sandbox{Status: compute_v1alpha.DEAD, StartupOutcome: compute_v1alpha.STARTUP_FAILED}).Encode).Attrs(), 0)
	require.NoError(t, err)

	manager := NewManager(testutils.TestLogger(t), server.EAC)
	reconcilePool(t, ctx, server, manager, pool)
	updated := getPool(t, ctx, server, id)
	assert.Equal(t, int64(1), updated.ConsecutiveCrashCount)
	assert.Equal(t, int64(5), updated.DesiredInstances, "a failed boot must not downsize four healthy instances")
	assert.Equal(t, int64(4), updated.ReadyInstances)
	assert.WithinDuration(t, time.Now().Add(10*time.Second), updated.CooldownUntil, 2*time.Second)
	assert.Len(t, listSandboxesForPool(t, ctx, server, pool), 5, "replacement waits for cooldown")
}

func TestCrashLoopCooldownCapsDesiredWithRunningSiblings(t *testing.T) {
	ctx := context.Background()
	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()
	pool := &compute_v1alpha.SandboxPool{
		Service: "web", DesiredInstances: 8,
		ReferencedByVersions: []entity.Id{"ver-1"},
		SandboxSpec:          compute_v1alpha.SandboxSpec{Version: "ver-1"},
	}
	id, err := server.Client.Create(ctx, "pool", pool)
	require.NoError(t, err)
	pool.ID = id
	for i := range 2 {
		_, err = server.Client.Create(ctx, fmt.Sprintf("running-%d", i),
			&compute_v1alpha.Sandbox{Status: compute_v1alpha.RUNNING, Spec: pool.SandboxSpec},
			entityserver.WithLabels(types.LabelSet("service", "web", "pool", id.String())))
		require.NoError(t, err)
	}
	server.Store.NowFunc = func() time.Time { return time.Now().Add(-20 * time.Second) }
	failedID, err := server.Client.Create(ctx, "quick-crash",
		&compute_v1alpha.Sandbox{Status: compute_v1alpha.RUNNING, StartupOutcome: compute_v1alpha.STARTUP_RUNNING, Spec: pool.SandboxSpec},
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", id.String())))
	require.NoError(t, err)
	server.Store.NowFunc = nil
	_, err = server.EAC.Patch(ctx, entity.New(entity.DBId, failedID,
		(&compute_v1alpha.Sandbox{Status: compute_v1alpha.DEAD}).Encode).Attrs(), 0)
	require.NoError(t, err)

	reconcilePool(t, ctx, server, NewManager(testutils.TestLogger(t), server.EAC), pool)
	updated := getPool(t, ctx, server, id)
	assert.Equal(t, int64(1), updated.ConsecutiveCrashCount)
	assert.Equal(t, int64(3), updated.DesiredInstances, "only one replacement may be queued beyond the two running siblings")
	assert.Equal(t, int64(2), updated.ReadyInstances)
}

func TestCooldownPreservesPendingSiblingsAfterTheyStart(t *testing.T) {
	ctx := context.Background()
	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()
	pool := &compute_v1alpha.SandboxPool{
		Service: "web", DesiredInstances: 5,
		ReferencedByVersions: []entity.Id{"ver-1"},
		SandboxSpec:          compute_v1alpha.SandboxSpec{Version: "ver-1"},
	}
	id, err := server.Client.Create(ctx, "pool", pool)
	require.NoError(t, err)
	pool.ID = id
	for i := range 4 {
		status := compute_v1alpha.RUNNING
		if i >= 2 {
			status = compute_v1alpha.PENDING
		}
		_, err = server.Client.Create(ctx, fmt.Sprintf("sibling-%d", i),
			&compute_v1alpha.Sandbox{Status: status, Spec: pool.SandboxSpec},
			entityserver.WithLabels(types.LabelSet("service", "web", "pool", id.String())))
		require.NoError(t, err)
	}
	_, err = server.Client.Create(ctx, "failed",
		&compute_v1alpha.Sandbox{Status: compute_v1alpha.DEAD, StartupOutcome: compute_v1alpha.STARTUP_FAILED, Spec: pool.SandboxSpec},
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", id.String())))
	require.NoError(t, err)
	manager := NewManager(testutils.TestLogger(t), server.EAC)
	reconcilePool(t, ctx, server, manager, pool)
	updated := getPool(t, ctx, server, id)
	assert.Equal(t, int64(5), updated.DesiredInstances)
	assert.Equal(t, int64(4), updated.CurrentInstances)
	assert.Equal(t, int64(2), updated.ReadyInstances)

	// Both pending siblings finish booting before the cooldown ends.
	for _, sb := range listSandboxesForPool(t, ctx, server, pool) {
		if sb.Status == compute_v1alpha.PENDING {
			_, err = server.EAC.Patch(ctx, entity.New(entity.DBId, sb.ID,
				(&compute_v1alpha.Sandbox{Status: compute_v1alpha.RUNNING, StartupOutcome: compute_v1alpha.STARTUP_RUNNING}).Encode).Attrs(), 0)
			require.NoError(t, err)
		}
	}
	_, err = server.EAC.Patch(ctx, entity.New(entity.DBId, id,
		(&compute_v1alpha.SandboxPool{CooldownUntil: time.Now().Add(-time.Second)}).Encode).Attrs(), 0)
	require.NoError(t, err)
	reconcilePool(t, ctx, server, manager, pool)
	updated = getPool(t, ctx, server, id)
	assert.Equal(t, int64(5), updated.DesiredInstances)
	assert.Equal(t, int64(5), updated.CurrentInstances, "a replacement may start without retiring a healthy sibling")
	assert.Equal(t, int64(4), updated.ReadyInstances)
}

func TestManagerLongStartupFailureBackoff(t *testing.T) {
	ctx := context.Background()
	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()
	pool := &compute_v1alpha.SandboxPool{
		Service: "web", DesiredInstances: 1,
		SandboxSpec: compute_v1alpha.SandboxSpec{Version: entity.Id("ver-1")},
	}
	id, err := server.Client.Create(ctx, "pool", pool)
	require.NoError(t, err)
	pool.ID = id
	manager := NewManager(testutils.TestLogger(t), server.EAC)

	for streak := int64(1); streak <= 2; streak++ {
		created := time.Now().Add(-6 * time.Minute)
		server.Store.NowFunc = func() time.Time { return created }
		sbID, err := server.Client.Create(ctx, fmt.Sprintf("failed-%d", streak),
			&compute_v1alpha.Sandbox{Status: compute_v1alpha.PENDING, Spec: pool.SandboxSpec},
			entityserver.WithLabels(types.LabelSet("service", "web", "pool", id.String())))
		require.NoError(t, err)
		server.Store.NowFunc = nil
		diedAt := time.Now().Add(-time.Duration(3-streak) * time.Second).Truncate(time.Millisecond).UTC()
		server.Store.NowFunc = func() time.Time { return diedAt }
		_, err = server.EAC.Patch(ctx, entity.New(entity.DBId, sbID,
			(&compute_v1alpha.Sandbox{Status: compute_v1alpha.DEAD, StartupOutcome: compute_v1alpha.STARTUP_FAILED}).Encode).Attrs(), 0)
		require.NoError(t, err)
		server.Store.NowFunc = nil
		before := time.Now()
		reconcilePool(t, ctx, server, manager, pool)
		updated := getPool(t, ctx, server, id)
		assert.Equal(t, streak, updated.ConsecutiveCrashCount)
		assert.WithinDuration(t, diedAt, updated.LastCrashTime, 0, "watermark must use the counted event, not reconciliation time")
		assert.WithinDuration(t, before.Add(backoffDuration(streak)), updated.CooldownUntil, 2*time.Second)
		assert.Equal(t, int64(0), updated.CurrentInstances)
		assert.Len(t, listSandboxesForPool(t, ctx, server, pool), int(streak), "no replacement during cooldown")
		// The same terminal entity must not increase the streak on another reconcile.
		reconcilePool(t, ctx, server, manager, pool)
		updated = getPool(t, ctx, server, id)
		assert.Equal(t, streak, updated.ConsecutiveCrashCount)
	}
	// A deployment clears the streak but preserves the failure watermark.
	_, err = server.EAC.Patch(ctx, []entity.Attr{
		entity.Ref(entity.DBId, id),
		entity.Int64(compute_v1alpha.SandboxPoolConsecutiveCrashCountId, 0),
		entity.Time(compute_v1alpha.SandboxPoolCooldownUntilId, time.Time{}),
	}, 0)
	require.NoError(t, err)
	reconcilePool(t, ctx, server, manager, pool)
	updated := getPool(t, ctx, server, id)
	assert.Equal(t, int64(0), updated.ConsecutiveCrashCount)
	assert.False(t, updated.LastCrashTime.IsZero())
}

// TestManagerHealthySandboxResetPersists verifies that clearing the crash
// streak after a sandbox proves healthy reaches the entity store. The cleared
// fields are zero values, which Encode() drops, so they must be written
// explicitly or the pool keeps its old streak.
func TestManagerHealthySandboxResetPersists(t *testing.T) {
	ctx := context.Background()
	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	pool := &compute_v1alpha.SandboxPool{
		Service: "web", DesiredInstances: 1,
		ReferencedByVersions:  []entity.Id{"ver-1"},
		ConsecutiveCrashCount: 2,
		CooldownUntil:         time.Now().Add(-time.Second),
		SandboxSpec:           compute_v1alpha.SandboxSpec{Version: "ver-1"},
	}
	id, err := server.Client.Create(ctx, "pool", pool)
	require.NoError(t, err)
	pool.ID = id

	// Running long enough to count as healthy.
	server.Store.NowFunc = func() time.Time { return time.Now().Add(-5 * time.Minute) }
	_, err = server.Client.Create(ctx, "healthy",
		&compute_v1alpha.Sandbox{Status: compute_v1alpha.RUNNING, Spec: pool.SandboxSpec},
		entityserver.WithLabels(types.LabelSet("service", "web", "pool", id.String())))
	require.NoError(t, err)
	server.Store.NowFunc = nil

	reconcilePool(t, ctx, server, NewManager(testutils.TestLogger(t), server.EAC), pool)

	updated := getPool(t, ctx, server, id)
	assert.Equal(t, int64(0), updated.ConsecutiveCrashCount)
	assert.True(t, updated.CooldownUntil.IsZero())
}

// TestScaleDownMissingVersionStaysQuiet covers a pool scaled to zero whose
// AppVersion was deleted while a reference lingers, so it waits for
// cleanupEmptyPools. The scale-down monitor revisits it every 30s meanwhile,
// so the miss must not land in the ERROR or WARN tiers.
func TestScaleDownMissingVersionStaysQuiet(t *testing.T) {
	ctx := context.Background()

	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	_, err := server.Client.Create(ctx, "orphan-pool", &compute_v1alpha.SandboxPool{
		Service:              "web",
		DesiredInstances:     0,
		ReferencedByVersions: []entity.Id{"app_version/gone"},
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version:   "app_version/gone",
			Container: []compute_v1alpha.SandboxSpecContainer{{Image: "test:latest"}},
		},
	})
	require.NoError(t, err)

	manager := NewManager(log, server.EAC)
	require.NoError(t, manager.checkAllPoolsForScaleDown(ctx))

	out := buf.String()
	assert.Contains(t, out, "app version is gone")
	assert.NotContains(t, out, "level=ERROR")
	assert.NotContains(t, out, "level=WARN")
}

// TestScaleDownMonitorPassesStopOnCancel checks that a pass interrupted by
// shutdown bails out instead of logging an ERROR for every remaining pool.
func TestScaleDownMonitorPassesStopOnCancel(t *testing.T) {
	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	for i := range 3 {
		_, err := server.Client.Create(context.Background(), fmt.Sprintf("pool-%d", i), &compute_v1alpha.SandboxPool{
			Service:              "web",
			DesiredInstances:     1,
			ReferencedByVersions: []entity.Id{"app_version/v1"},
			SandboxSpec: compute_v1alpha.SandboxSpec{
				Version:   "app_version/v1",
				Container: []compute_v1alpha.SandboxSpecContainer{{Image: "test:latest"}},
			},
		})
		require.NoError(t, err)
	}
	_, err := server.Client.Create(context.Background(), "sb-pending", &compute_v1alpha.Sandbox{
		Status: compute_v1alpha.PENDING,
	})
	require.NoError(t, err)

	manager := NewManager(log, server.EAC)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	assert.Error(t, manager.checkAllPoolsForScaleDown(ctx))
	assert.Error(t, manager.cleanupEmptyPools(ctx))
	assert.Error(t, manager.checkForStalePendingSandboxes(ctx))
	assert.NotContains(t, buf.String(), "level=ERROR")
	assert.NotContains(t, buf.String(), "level=WARN")
}

// A scale-down computed from a stale read must not overwrite a scale-up that
// landed in between.
func TestScaleDownDoesNotOverwriteConcurrentScaleUp(t *testing.T) {
	ctx := context.Background()
	server, cleanup := testutils.NewInMemEntityServer(t)
	defer cleanup()

	pool := &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 3,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version:   entity.Id("ver-1"),
			Container: []compute_v1alpha.SandboxSpecContainer{{Image: "test:latest"}},
		},
	}
	poolID, err := server.Client.Create(ctx, "test-pool", pool)
	require.NoError(t, err)
	pool.ID = poolID

	for i := range 3 {
		_, err = server.Client.Create(ctx, fmt.Sprintf("sb-%d", i), &compute_v1alpha.Sandbox{
			Status:       compute_v1alpha.RUNNING,
			LastActivity: time.Now().Add(-10 * time.Minute),
			Spec:         pool.SandboxSpec,
		}, entityserver.WithLabels(types.LabelSet("service", pool.Service, "pool", poolID.String())))
		require.NoError(t, err)
	}

	staleRes, err := server.EAC.Get(ctx, poolID.String())
	require.NoError(t, err)
	staleRevision := staleRes.Entity().Revision()

	// The activator scales up after the monitor read the pool.
	_, err = server.EAC.Patch(ctx, []entity.Attr{
		entity.Ref(entity.DBId, poolID),
		entity.Int64(compute_v1alpha.SandboxPoolDesiredInstancesId, 6),
	}, staleRevision)
	require.NoError(t, err)

	manager := NewManager(testutils.TestLogger(t), server.EAC)
	require.NoError(t, manager.checkPoolForScaleDown(ctx, pool, staleRevision, time.Second, 0))

	assert.Equal(t, int64(6), getPool(t, ctx, server, poolID).DesiredInstances,
		"the scale-up must survive a scale-down computed from the earlier read")
}
