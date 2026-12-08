package sandboxpool

import (
	"context"
	"strconv"
	"time"

	"miren.dev/runtime/api/compute"
	"miren.dev/runtime/api/compute/compute_v1alpha"
	"miren.dev/runtime/api/core/core_v1alpha"
	"miren.dev/runtime/pkg/entity"
)

const (
	// StartupOrderWindow is how long after startup cold pools start in tier order.
	StartupOrderWindow = 10 * time.Minute

	// StartupTierWaitLimit caps how long a pool waits on earlier tiers, so one
	// that fails to come up can't delay the later tiers indefinitely.
	StartupTierWaitLimit = 3 * time.Minute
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

// startupTier returns a pool's explicit tier, or 3 for addons and 5 otherwise.
func startupTier(pool *compute_v1alpha.SandboxPool) int {
	if n, err := strconv.Atoi(pool.StartupTier); err == nil && n >= 0 && n <= 6 {
		return n
	}
	if compute.SandboxKind(&compute_v1alpha.Sandbox{Spec: pool.SandboxSpec}) == compute.KindAddon {
		return 3
	}
	return 5
}

// holdForEarlierTiers reports whether a pool with no live sandboxes should wait
// for earlier startup tiers before scaling up.
func (m *Manager) holdForEarlierTiers(ctx context.Context, pool *compute_v1alpha.SandboxPool, live int64) bool {
	g := m.tiers
	now := g.now()
	since, waiting := g.waitingSince[pool.ID]

	var blocker *compute_v1alpha.SandboxPool
	if live == 0 && now.Sub(g.startedAt) < StartupOrderWindow {
		var err error
		blocker, err = m.earlierTierBlocker(ctx, pool, now)
		if err != nil {
			m.log.Warn("startup tier check failed, starting pool", "pool", pool.ID, "error", err)
		}
	}

	switch {
	case blocker == nil:
		if waiting {
			m.log.Info("earlier startup tiers ready, starting pool", "pool", pool.ID, "waited", now.Sub(since).Round(time.Second))
		}
	case !waiting:
		g.waitingSince[pool.ID] = now
		m.log.Info("holding pool for earlier startup tier",
			"pool", pool.ID, "tier", startupTier(pool), "waiting_on", blocker.ID, "waiting_on_tier", startupTier(blocker))
		return true
	case now.Sub(since) < StartupTierWaitLimit:
		return true
	default:
		m.log.Warn("earlier startup tier still not ready, starting pool anyway",
			"pool", pool.ID, "waiting_on", blocker.ID, "waited", now.Sub(since).Round(time.Second))
	}

	delete(g.waitingSince, pool.ID)
	return false
}

// earlierTierBlocker returns an earlier-tier pool that lacks its desired RUNNING
// sandboxes, or nil. It counts sandbox entities because right after a reboot
// a pool's ReadyInstances still describes the sandboxes from before it.
func (m *Manager) earlierTierBlocker(ctx context.Context, pool *compute_v1alpha.SandboxPool, now time.Time) (*compute_v1alpha.SandboxPool, error) {
	pools, err := m.eac.List(ctx, entity.Ref(entity.EntityKind, compute_v1alpha.KindSandboxPool))
	if err != nil {
		return nil, err
	}

	tier := startupTier(pool)
	var earlier []*compute_v1alpha.SandboxPool
	for _, ent := range pools.Values() {
		var p compute_v1alpha.SandboxPool
		p.Decode(ent.Entity())
		// A pool in crash cooldown isn't coming up soon, so don't wait on it.
		if p.DesiredInstances > 0 && now.After(p.CooldownUntil) && startupTier(&p) < tier {
			earlier = append(earlier, &p)
		}
	}
	if len(earlier) == 0 {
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

	for _, p := range earlier {
		if running[p.ID.String()] < p.DesiredInstances {
			return p, nil
		}
	}
	return nil, nil
}
