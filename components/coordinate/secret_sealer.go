package coordinate

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"miren.dev/runtime/pkg/secret"
)

// secretSealer is the secret.Resolver the coordinator's config-writing servers
// use. Beyond resolving, it lets config pinning store sensitive values as secrets
// the app owns (see secret.Sealer).
type secretSealer struct {
	*secret.Registry
}

var _ secret.Sealer = (*secretSealer)(nil)

// ConfigSecrets returns the resolver for servers that mint config versions, or
// nil when the store hasn't started.
func (c *SecretStore) ConfigSecrets() secret.Resolver {
	if c.registry == nil {
		return nil
	}
	return &secretSealer{Registry: c.registry}
}

func (s *secretSealer) Seal(ctx context.Context, app, path string, value []byte) (string, string, error) {
	w, err := s.Writable(secret.ClusterBackendName)
	if err != nil {
		return "", "", err
	}
	owned, ok := w.(secret.OwnedBackend)
	if !ok {
		return "", "", fmt.Errorf("the %s secret backend can't record an owning app", secret.ClusterBackendName)
	}

	// Require: a secret already at this path that belongs to no app was put
	// there by an operator, and quietly writing an app's value into it would
	// leave it readable by every app.
	//
	// The reference carries the version this write produced rather than
	// floating: pinning would otherwise resolve "current" a moment later, and a
	// concurrent write to the same key could slip in between and hand this
	// config the other writer's value.
	version, _, err := owned.PutOwned(ctx, path, value, secret.Ownership{App: app, Require: true})
	if errors.Is(err, secret.ErrNotOwned) {
		// Every later write to the app seals its whole config and hits this
		// again, so say exactly what's in the way and how to clear it.
		return "", "", fmt.Errorf("%w: %s already holds a shared secret, so this app's sensitive value can't be stored there. "+
			"To use the shared secret, %s; to keep the two apart, move the shared secret to another path",
			err, path, refAdvice(path))
	}
	if err != nil {
		return "", "", err
	}
	return secret.ClusterBackendName, secret.FormatRef(path, version), nil
}

// refAdvice says how to point the variable sealed at path to the secret
// already there instead. The path's shape says which kind of variable it is
// (see secret.SealPath and secret.TaskSealPath), and each is changed a
// different way: a service variable needs -S, or env set would add an
// app-wide variable and leave the conflicting one in place, and task env can
// only be changed in app.toml.
func refAdvice(path string) string {
	parts := strings.Split(path, "/")
	for i := range parts {
		parts[i] = secret.SegmentName(parts[i])
	}
	switch {
	case len(parts) == 4 && parts[1] == "tasks":
		return fmt.Sprintf("reference it from task %s's env in app.toml (backend %q, ref %q) and redeploy", parts[2], secret.ClusterBackendName, path)
	case len(parts) == 3:
		return fmt.Sprintf("reference it with `miren env set -S %s -e %s --ref %s`", parts[1], parts[2], path)
	default:
		return fmt.Sprintf("reference it with `miren env set -e %s --ref %s`", parts[len(parts)-1], path)
	}
}
