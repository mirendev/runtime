package secret

import (
	"context"
	"fmt"
	"strings"
)

// EnvSecret names a secret that a container receives as an environment
// variable.
type EnvSecret struct {
	Key     string
	Backend string
	Ref     string
}

// ContainerEnv is a container's environment as its spec describes it: literal
// env entries, plus the secrets projected into env alongside them.
type ContainerEnv struct {
	Env     []string
	Secrets []EnvSecret

	// Typed means secrets arrive only through Secrets, so every Env value is a
	// literal and is never resolved, even one that looks like a sentinel. A
	// spec built before the typed field existed leaves it unset, and its
	// sentinels are resolved as they always were.
	Typed bool
}

// MaterializeContainerEnv returns the environment a container starts with:
// literal entries as they are, and every secret resolved to its value. The
// input is left untouched.
//
// This is the point of use: the value exists in the returned slice, in memory,
// and goes straight into the container's process environment. Nothing here
// writes to disk, and the spec these values came from keeps carrying only
// references.
//
// An env entry whose key a typed secret also names is dropped in favour of the
// secret. During the transition the spec carries both, so that an older runner
// that only understands sentinels still gets the secret; a runner that
// understands the typed field must not resolve it twice or let the sentinel win.
//
// It fails rather than degrading. An app started with a placeholder where its
// credential should be does not fail at boot in a way anyone can read — it
// fails later, deep in whatever the credential was for. A missing resolver, an
// unknown backend, a revoked version, and an unreadable reference are all
// errors here, so the failure lands where it can name the variable.
//
// It is also where ownership is finally enforced. A secret that belongs to an
// app is handed only to that app's sandboxes, whatever path the reference took
// to get here. Pinning refuses such a reference much earlier, with a better
// error, but this check does not depend on every write path having pinned.
// app reports the id of the app the sandbox belongs to (empty for none, which
// receives only unowned secrets). It is called at most once, and only when
// there is a secret to resolve, so a sandbox with no secrets costs no lookup. A
// resolver that is an AppResolver is also told the app, so a remote
// coordinator can refuse an owned secret before the plaintext ever leaves it.
func MaterializeContainerEnv(ctx context.Context, resolver Resolver, ce ContainerEnv, app func(context.Context) (string, error)) ([]string, error) {
	legacy := !ce.Typed && containsSentinel(ce.Env)

	// Most sandboxes reference no secrets at all. Detect that first so the
	// common path allocates nothing and never needs a resolver.
	if len(ce.Secrets) == 0 && !legacy {
		return ce.Env, nil
	}

	m := &materializer{ctx: ctx, resolver: resolver, app: app}
	m.forApp, m.tellsApp = resolver.(AppResolver)

	covered := make(map[string]bool, len(ce.Secrets))
	for _, s := range ce.Secrets {
		if s.Key == "" {
			return nil, fmt.Errorf("secret %s:%s names no environment variable to project into", s.Backend, s.Ref)
		}
		covered[s.Key] = true
	}

	out := make([]string, 0, len(ce.Env)+len(ce.Secrets))
	for _, entry := range ce.Env {
		key, value, found := strings.Cut(entry, "=")
		if found && covered[key] {
			continue
		}
		if !legacy || !found || !strings.HasPrefix(value, SentinelScheme) {
			out = append(out, entry)
			continue
		}

		backend, ref, ok := ParseSentinel(value)
		if !ok {
			return nil, MalformedSentinelError{Key: key}
		}
		val, err := m.resolve(key, backend, ref)
		if err != nil {
			return nil, err
		}
		out = append(out, key+"="+val)
	}

	for _, s := range ce.Secrets {
		if s.Backend == "" || s.Ref == "" {
			return nil, fmt.Errorf("environment variable %s names a secret but its backend or reference is empty", s.Key)
		}
		val, err := m.resolve(s.Key, s.Backend, s.Ref)
		if err != nil {
			return nil, err
		}
		out = append(out, s.Key+"="+val)
	}

	return out, nil
}

// MaterializeEnv resolves the sentinels in an environment that predates the
// typed secret field. See MaterializeContainerEnv.
func MaterializeEnv(ctx context.Context, resolver Resolver, env []string, app func(context.Context) (string, error)) ([]string, error) {
	return MaterializeContainerEnv(ctx, resolver, ContainerEnv{Env: env}, app)
}

// materializer resolves one container's secrets, looking up the sandbox's app
// at most once however many secrets it holds.
type materializer struct {
	ctx      context.Context
	resolver Resolver
	app      func(context.Context) (string, error)

	forApp   AppResolver
	tellsApp bool

	owner       string
	ownerLoaded bool
}

func (m *materializer) loadOwner(key string) error {
	if m.ownerLoaded {
		return nil
	}
	m.ownerLoaded = true
	if m.app == nil {
		return nil
	}
	var err error
	if m.owner, err = m.app(m.ctx); err != nil {
		return fmt.Errorf("cannot materialize environment variable %s: finding the sandbox's app: %w", key, err)
	}
	return nil
}

func (m *materializer) resolve(key, backend, ref string) (string, error) {
	if m.resolver == nil {
		return "", fmt.Errorf("environment variable %s references secret %s:%s but no secret backends are available here", key, backend, ref)
	}

	var val SecretValue
	var err error
	if m.tellsApp {
		if err := m.loadOwner(key); err != nil {
			return "", err
		}
		val, err = m.forApp.ResolveRefForApp(m.ctx, backend, ref, m.owner)
	} else {
		val, err = m.resolver.ResolveRef(m.ctx, backend, ref)
	}
	if err != nil {
		return "", fmt.Errorf("cannot materialize environment variable %s: %w", key, err)
	}

	if val.Owner != "" {
		if err := m.loadOwner(key); err != nil {
			return "", err
		}
		if err := CheckOwner(val, m.owner); err != nil {
			return "", fmt.Errorf("cannot materialize environment variable %s: %w", key, err)
		}
	}

	return string(val.Bytes), nil
}

func containsSentinel(env []string) bool {
	for _, entry := range env {
		if _, value, found := strings.Cut(entry, "="); found && strings.HasPrefix(value, SentinelScheme) {
			return true
		}
	}
	return false
}
