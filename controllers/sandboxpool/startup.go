package sandboxpool

import (
	"context"
	"time"

	"miren.dev/runtime/api/compute"
	"miren.dev/runtime/api/compute/compute_v1alpha"
	"miren.dev/runtime/api/core/core_v1alpha"
	"miren.dev/runtime/pkg/entity"
)

const (
	// StartupOrderWindow is how long after startup cold app pools wait for addons.
	StartupOrderWindow = 10 * time.Minute

	// StartupAddonWaitLimit caps how long a pool waits on addons, so one that
	// fails to come up can't delay apps indefinitely.
	StartupAddonWaitLimit = 3 * time.Minute
)

// startupOrder needs no lock: the pool controller runs a single worker.
type startupOrder struct {
	startedAt    time.Time
	now          func() time.Time
	waitingSince map[entity.Id]time.Time
}

func newStartupOrder() *startupOrder {
	return &startupOrder{
		startedAt:    time.Now(),
		now:          time.Now,
		waitingSince: make(map[entity.Id]time.Time),
	}
}

func isAddonPool(pool *compute_v1alpha.SandboxPool) bool {
	return compute.SandboxKind(&compute_v1alpha.Sandbox{Spec: pool.SandboxSpec}) == compute.KindAddon
}

// holdForAddons reports whether an app pool with no live sandboxes should wait
// for the cluster's addons before scaling up.
func (m *Manager) holdForAddons(ctx context.Context, pool *compute_v1alpha.SandboxPool, live int64) bool {
	g := m.startup
	now := g.now()
	since, waiting := g.waitingSince[pool.ID]

	var blocker *compute_v1alpha.SandboxPool
	if live == 0 && !isAddonPool(pool) && now.Sub(g.startedAt) < StartupOrderWindow {
		var err error
		blocker, err = m.addonNotReady(ctx, now)
		if err != nil {
			m.log.Warn("addon readiness check failed, starting pool", "pool", pool.ID, "error", err)
		}
	}

	switch {
	case blocker == nil:
		if waiting {
			m.log.Info("addons ready, starting pool", "pool", pool.ID, "waited", now.Sub(since).Round(time.Second))
		}
	case !waiting:
		g.waitingSince[pool.ID] = now
		m.log.Info("holding pool until addons are running", "pool", pool.ID, "waiting_on", blocker.ID)
		return true
	case now.Sub(since) < StartupAddonWaitLimit:
		return true
	default:
		m.log.Warn("addon still not ready, starting pool anyway",
			"pool", pool.ID, "waiting_on", blocker.ID, "waited", now.Sub(since).Round(time.Second))
	}

	delete(g.waitingSince, pool.ID)
	return false
}

// addonNotReady returns an addon pool that lacks its desired RUNNING
// sandboxes, or nil. It counts sandbox entities because right after a reboot
// a pool's ReadyInstances still describes the sandboxes from before it.
func (m *Manager) addonNotReady(ctx context.Context, now time.Time) (*compute_v1alpha.SandboxPool, error) {
	pools, err := m.eac.List(ctx, entity.Ref(entity.EntityKind, compute_v1alpha.KindSandboxPool))
	if err != nil {
		return nil, err
	}

	var addons []*compute_v1alpha.SandboxPool
	for _, ent := range pools.Values() {
		var p compute_v1alpha.SandboxPool
		p.Decode(ent.Entity())
		// A pool in crash cooldown isn't coming up soon, so don't wait on it.
		if p.DesiredInstances > 0 && now.After(p.CooldownUntil) && isAddonPool(&p) {
			addons = append(addons, &p)
		}
	}
	if len(addons) == 0 {
		return nil, nil
	}

	sandboxes, err := m.eac.List(ctx, entity.Ref(entity.EntityKind, compute_v1alpha.KindSandbox))
	if err != nil {
		return nil, err
	}
	running := make(map[string]int64)
	for _, ent := range sandboxes.Values() {
		var sb compute_v1alpha.Sandbox
		sb.Decode(ent.Entity())
		if sb.Status == compute_v1alpha.RUNNING {
			var md core_v1alpha.Metadata
			md.Decode(ent.Entity())
			poolLabel, _ := md.Labels.Get("pool")
			running[poolLabel]++
		}
	}

	for _, p := range addons {
		if running[p.ID.String()] < p.DesiredInstances {
			return p, nil
		}
	}
	return nil, nil
}
