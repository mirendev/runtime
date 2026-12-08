package sandboxpool

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"miren.dev/runtime/api/compute/compute_v1alpha"
	"miren.dev/runtime/api/entityserver"
	"miren.dev/runtime/pkg/entity"
	"miren.dev/runtime/pkg/entity/testutils"
	"miren.dev/runtime/pkg/entity/types"
)

// coldBoot is a cluster that just came up: pools that want sandboxes, with
// whatever ran before the reboot already marked DEAD.
type coldBoot struct {
	t       *testing.T
	ctx     context.Context
	server  *testutils.InMemEntityServer
	manager *Manager
	clock   time.Time
}

func newColdBoot(t *testing.T) *coldBoot {
	server, cleanup := testutils.NewInMemEntityServer(t)
	t.Cleanup(cleanup)
	cb := &coldBoot{
		t:      t,
		ctx:    context.Background(),
		server: server,
		clock:  time.Now(),
	}
	cb.manager = NewManager(testutils.TestLogger(t), server.EAC)
	cb.manager.tiers.startedAt = cb.clock
	cb.manager.tiers.now = func() time.Time { return cb.clock }
	return cb
}

func (cb *coldBoot) advance(d time.Duration) { cb.clock = cb.clock.Add(d) }

func (cb *coldBoot) addonPool(name string) *compute_v1alpha.SandboxPool {
	return cb.pool(name, &compute_v1alpha.SandboxPool{
		Service:          "postgres",
		DesiredInstances: 1,
		ReadyInstances:   1, // stale: describes the sandbox that ran before the reboot
		SandboxSpec: compute_v1alpha.SandboxSpec{
			LogAttribute: types.LabelSet("addon", "postgresql"),
			Container:    []compute_v1alpha.SandboxSpecContainer{{Name: "addon", Image: "postgres:17"}},
		},
	})
}

func (cb *coldBoot) appPool(name, tier string) *compute_v1alpha.SandboxPool {
	return cb.pool(name, &compute_v1alpha.SandboxPool{
		Service:          "web",
		DesiredInstances: 1,
		StartupTier:      tier,
		SandboxSpec: compute_v1alpha.SandboxSpec{
			Version:      entity.Id("ver-" + name),
			LogAttribute: types.LabelSet("miren.stage", "app-run"),
			Container:    []compute_v1alpha.SandboxSpecContainer{{Name: "app", Image: name + ":latest"}},
		},
	})
}

func (cb *coldBoot) pool(name string, pool *compute_v1alpha.SandboxPool) *compute_v1alpha.SandboxPool {
	id, err := cb.server.Client.Create(cb.ctx, name, pool)
	require.NoError(cb.t, err)
	pool.ID = id
	return pool
}

func (cb *coldBoot) sandbox(pool *compute_v1alpha.SandboxPool, name string, status compute_v1alpha.SandboxStatus) {
	_, err := cb.server.Client.Create(cb.ctx, name, &compute_v1alpha.Sandbox{Status: status, Spec: pool.SandboxSpec},
		entityserver.WithLabels(types.LabelSet("service", pool.Service, "pool", pool.ID.String())))
	require.NoError(cb.t, err)
}

// markRunning plays the runner: every sandbox in the pool finished booting.
func (cb *coldBoot) markRunning(pool *compute_v1alpha.SandboxPool) {
	for _, sb := range listSandboxesForPool(cb.t, cb.ctx, cb.server, pool) {
		if sb.Status == compute_v1alpha.PENDING {
			_, err := cb.server.EAC.Patch(cb.ctx, entity.New(
				entity.Ref(entity.DBId, sb.ID),
				entity.Ref(compute_v1alpha.SandboxStatusId, compute_v1alpha.SandboxStatusRunningId),
			).Attrs(), 0)
			require.NoError(cb.t, err)
		}
	}
}

func (cb *coldBoot) reconcile(pool *compute_v1alpha.SandboxPool) {
	reconcilePool(cb.t, cb.ctx, cb.server, cb.manager, pool)
}

func (cb *coldBoot) pending(pool *compute_v1alpha.SandboxPool) int {
	n := 0
	for _, sb := range listSandboxesForPool(cb.t, cb.ctx, cb.server, pool) {
		if sb.Status == compute_v1alpha.PENDING || sb.Status == compute_v1alpha.RUNNING {
			n++
		}
	}
	return n
}

// A rebooted node whose apps reconcile before the shared database they all
// use (#1463). They must wait for it instead of taking the runner's start
// slots.
func TestColdBootStartsAddonsBeforeApps(t *testing.T) {
	cb := newColdBoot(t)
	app := cb.appPool("blog", "")
	db := cb.addonPool("pg-shared")

	cb.reconcile(app)
	assert.Zero(t, cb.pending(app), "app must wait while its addon tier has nothing running, despite the pool's stale ready count")

	cb.reconcile(db)
	assert.Equal(t, 1, cb.pending(db), "addon tier starts immediately")

	cb.advance(10 * time.Second)
	cb.reconcile(app)
	assert.Zero(t, cb.pending(app), "a PENDING addon is not ready yet")

	cb.markRunning(db)
	cb.advance(10 * time.Second)
	cb.reconcile(app)
	assert.Equal(t, 1, cb.pending(app), "app starts once the addon tier is RUNNING")
	assert.Empty(t, cb.manager.tiers.waitingSince, "a released pool is no longer tracked")
}

func TestOperatorTiersOrderApps(t *testing.T) {
	cb := newColdBoot(t)
	late := cb.appPool("reports", "6")
	general := cb.appPool("blog", "")
	early := cb.appPool("auth", "4")

	cb.reconcile(late)
	cb.reconcile(general)
	cb.reconcile(early)
	assert.Zero(t, cb.pending(late))
	assert.Zero(t, cb.pending(general))
	assert.Equal(t, 1, cb.pending(early), "early apps (4) start ahead of the default app tier")

	cb.markRunning(early)
	cb.reconcile(late)
	cb.reconcile(general)
	assert.Zero(t, cb.pending(late), "late stage still waits on general apps")
	assert.Equal(t, 1, cb.pending(general))

	cb.markRunning(general)
	cb.reconcile(late)
	assert.Equal(t, 1, cb.pending(late))
}

func TestColdBootWaitIsCapped(t *testing.T) {
	cb := newColdBoot(t)
	app := cb.appPool("blog", "")
	db := cb.addonPool("pg-shared")
	cb.reconcile(db) // boots but never reaches RUNNING

	cb.reconcile(app)
	cb.advance(StartupTierWaitLimit - time.Second)
	cb.reconcile(app)
	assert.Zero(t, cb.pending(app), "still within the wait limit")

	cb.advance(time.Second)
	cb.reconcile(app)
	assert.Equal(t, 1, cb.pending(app), "an earlier tier that never comes up must not hold the app forever")
}

func TestStartupOrderingOnlyAppliesToColdPoolsInWindow(t *testing.T) {
	t.Run("after the startup window", func(t *testing.T) {
		cb := newColdBoot(t)
		app := cb.appPool("blog", "")
		cb.addonPool("pg-shared")
		cb.advance(StartupOrderWindow + time.Second)

		cb.reconcile(app)
		assert.Equal(t, 1, cb.pending(app), "an idle app waking later must not wait on an unrelated deploy")
	})

	t.Run("pool already serving", func(t *testing.T) {
		cb := newColdBoot(t)
		app := cb.appPool("blog", "")
		app.DesiredInstances = 2
		_, err := cb.server.EAC.Patch(cb.ctx, entity.New(
			entity.Ref(entity.DBId, app.ID),
			entity.Int64(compute_v1alpha.SandboxPoolDesiredInstancesId, 2),
		).Attrs(), 0)
		require.NoError(t, err)
		cb.sandbox(app, "blog-running", compute_v1alpha.RUNNING)
		cb.addonPool("pg-shared")

		cb.reconcile(app)
		assert.Equal(t, 2, cb.pending(app), "scaling a live pool is not a cold start")
	})

	t.Run("earlier tier in crash cooldown", func(t *testing.T) {
		cb := newColdBoot(t)
		app := cb.appPool("blog", "")
		db := cb.addonPool("pg-shared")
		_, err := cb.server.EAC.Patch(cb.ctx, entity.New(
			entity.Ref(entity.DBId, db.ID),
			entity.Time(compute_v1alpha.SandboxPoolCooldownUntilId, cb.clock.Add(time.Minute)),
		).Attrs(), 0)
		require.NoError(t, err)

		cb.reconcile(app)
		assert.Equal(t, 1, cb.pending(app), "a crash-looping addon is not worth waiting on")
	})

	t.Run("scaled to zero earlier tier", func(t *testing.T) {
		cb := newColdBoot(t)
		app := cb.appPool("blog", "")
		early := cb.appPool("auth", "4")
		_, err := cb.server.EAC.Patch(cb.ctx, entity.New(
			entity.Ref(entity.DBId, early.ID),
			entity.Int64(compute_v1alpha.SandboxPoolDesiredInstancesId, 0),
		).Attrs(), 0)
		require.NoError(t, err)

		cb.reconcile(app)
		assert.Equal(t, 1, cb.pending(app), "an earlier-tier pool that wants nothing is not starting")
	})
}

func TestStartupTierDefaults(t *testing.T) {
	addon := compute_v1alpha.SandboxSpec{LogAttribute: types.LabelSet("addon", "postgresql")}
	for _, tc := range []struct {
		name string
		pool compute_v1alpha.SandboxPool
		want int
	}{
		{"addon default", compute_v1alpha.SandboxPool{SandboxSpec: addon}, 3},
		{"app default", compute_v1alpha.SandboxPool{}, 5},
		{"explicit zero", compute_v1alpha.SandboxPool{StartupTier: "0"}, 0},
		{"explicit overrides kind", compute_v1alpha.SandboxPool{SandboxSpec: addon, StartupTier: "6"}, 6},
		{"out of range falls back", compute_v1alpha.SandboxPool{SandboxSpec: addon, StartupTier: "9"}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, startupTier(&tc.pool))
		})
	}
}
