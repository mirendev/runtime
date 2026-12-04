package commands

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"miren.dev/mflags"
	"miren.dev/runtime/clientconfig"
	"miren.dev/runtime/pkg/cloudapi"
	"miren.dev/runtime/pkg/cloudcli"
	"miren.dev/runtime/pkg/ui"
)

// `miren cloud api` is built from the spec cloud serves at /api/v2/spec.
// Nothing here knows about any particular endpoint: cloud's api.yml files
// decide what commands exist, and pkg/cloudcli turns its hints into flags,
// arguments and tables. What lives here is only what the engine can't know:
// which identity and cloud, where the spec is cached, and how a local name
// becomes a cloud ID.

// specTTL is how long a cached spec is trusted without asking. After it, the
// next `cloud api` command revalidates with an ETag, which costs one round
// trip and no body when nothing changed.
const specTTL = 10 * time.Minute

func registerCloudAPICommands(d *mflags.Dispatcher) {
	d.Dispatch("cloud api", Section("cloud api", "Call Miren Cloud's API",
		"Commands here are built from the API description Miren Cloud serves, so they track cloud without CLI releases. `raw` reaches any endpoint."))

	d.Dispatch("cloud api raw", Infer("cloud api raw", "Send a request to any Miren Cloud API endpoint", CloudAPIRaw,
		WithExample(mflags.Example{Name: "Read a cluster", Body: "miren cloud api raw GET /clusters/cluster-abc123"}),
		WithExample(mflags.Example{Name: "Send a body", Body: `miren cloud api raw PATCH /clusters/cluster-abc123 --data '{"tags":{"env":"prod"}}'`}),
	))
	d.Dispatch("cloud api refresh", Infer("cloud api refresh", "Fetch the latest API description from Miren Cloud", CloudAPIRefresh))

	// Only commands under `cloud api` need the spec, and reading it can mean
	// a network round trip, so other commands don't pay for it.
	if !invokesCloudAPI(os.Args[1:]) {
		return
	}
	engine, err := cloudAPIEngine(context.Background(), false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: %v\n", err)
		return
	}
	resources := engine.Resources()
	for _, name := range slices.Sorted(maps.Keys(resources)) {
		d.Dispatch("cloud api "+name, Section("cloud api "+name, resources[name], ""))
	}
	engine.Register(d, "cloud api")
}

// invokesCloudAPI reports whether args name a `cloud api` command other than
// raw and refresh, which don't need the spec.
func invokesCloudAPI(args []string) bool {
	var words []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			words = append(words, a)
		}
	}
	if len(words) < 2 || words[0] != "cloud" || words[1] != "api" {
		return false
	}
	return len(words) == 2 || (words[2] != "raw" && words[2] != "refresh")
}

func cloudAPIEngine(ctx context.Context, forceRefresh bool) (*cloudcli.Engine, error) {
	config, err := clientconfig.LoadConfig()
	if err != nil && !errors.Is(err, clientconfig.ErrNoConfig) {
		return nil, err
	}
	_, identity, err := defaultCloudIdentity(config, "")
	if err != nil {
		return nil, err
	}
	data, err := cachedSpec(ctx, identity.Issuer, forceRefresh)
	if err != nil {
		return nil, err
	}
	spec, err := cloudcli.ParseSpec(data)
	if err != nil {
		return nil, err
	}
	return &cloudcli.Engine{
		Spec: spec,
		Out:  os.Stdout,
		Connect: func(ctx context.Context, requested string) (cloudcli.Backend, error) {
			return connectCloudAPI(config, requested)
		},
		Confirm: func(prompt string) (bool, error) {
			if !ui.IsInteractive() {
				return false, fmt.Errorf("confirmation requires a terminal; pass --yes")
			}
			return ui.Confirm(ui.WithMessage(prompt), ui.WithDefault(false))
		},
	}, nil
}

// defaultCloudIdentity picks the identity to talk to cloud with: the one
// asked for, the only one there is, or the active cluster's.
func defaultCloudIdentity(config *clientconfig.Config, requested string) (string, *clientconfig.IdentityConfig, error) {
	if config == nil || !config.HasIdentities() {
		return "", nil, fmt.Errorf("no cloud identity configured; run 'miren cloud login' first")
	}
	name := requested
	if name == "" {
		names := config.GetIdentityNames()
		switch {
		case len(names) == 1:
			name = names[0]
		default:
			if active, err := config.GetActiveCluster(); err == nil && active.Identity != "" {
				name = active.Identity
			} else {
				return "", nil, fmt.Errorf("several identities configured, pick one with --identity: %s", strings.Join(names, ", "))
			}
		}
	}
	identity, err := lookupIdentity(config, name)
	if err != nil {
		return "", nil, err
	}
	if identity.Issuer == "" {
		return "", nil, fmt.Errorf("identity %q has no cloud issuer", name)
	}
	return name, identity, nil
}

// cachedSpec returns the cloud's spec from ~/.cache/miren/cloudapi, keyed by
// cloud URL. One copy per cloud, not per identity: the spec describes the
// API's shape, not what the caller may do.
func cachedSpec(ctx context.Context, cloudURL string, forceRefresh bool) ([]byte, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(home, ".cache", "miren", "cloudapi")
	sum := sha256.Sum256([]byte(cloudURL))
	base := filepath.Join(dir, hex.EncodeToString(sum[:8]))
	specPath, etagPath := base+".json", base+".etag"

	cached, readErr := os.ReadFile(specPath)
	if readErr == nil && !forceRefresh {
		if info, err := os.Stat(specPath); err == nil && time.Since(info.ModTime()) < specTTL {
			return cached, nil
		}
	}
	etag := ""
	if readErr == nil && !forceRefresh {
		if b, err := os.ReadFile(etagPath); err == nil {
			etag = strings.TrimSpace(string(b))
		}
	}

	fresh, newETag, notModified, err := cloudapi.FetchSpec(ctx, cloudURL, etag)
	if err != nil {
		if readErr == nil {
			// Offline or cloud is having a moment: a stale spec beats no
			// commands, and the request itself will say if it's wrong.
			fmt.Fprintf(os.Stderr, "Warning: using cached API description (%v)\n", err)
			return cached, nil
		}
		return nil, fmt.Errorf("couldn't fetch the cloud API description: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if notModified {
		now := time.Now()
		_ = os.Chtimes(specPath, now, now)
		return cached, nil
	}
	if err := os.WriteFile(specPath, fresh, 0o600); err != nil {
		return nil, err
	}
	_ = os.WriteFile(etagPath, []byte(newETag), 0o600)
	return fresh, nil
}

// cloudAPIBackend is the engine's view of cloud: an authenticated client,
// plus the local names this machine knows.
type cloudAPIBackend struct {
	client *cloudapi.Client
	config *clientconfig.Config
}

func connectCloudAPI(config *clientconfig.Config, requested string) (*cloudAPIBackend, error) {
	name, identity, err := defaultCloudIdentity(config, requested)
	if err != nil {
		return nil, err
	}
	client, err := cloudClient(config, name, identity)
	if err != nil {
		return nil, err
	}
	return &cloudAPIBackend{client: client, config: config}, nil
}

func (b *cloudAPIBackend) Do(ctx context.Context, method, path string, query url.Values, contentType string, body []byte) (int, []byte, error) {
	return b.client.Do(ctx, method, path, query, contentType, body)
}

// Resolve turns a name into a cloud ID. A cluster may be named by its cloud
// ID, by the name it was added under locally (`miren cluster list`), or by
// its name in cloud (`miren cluster available`).
func (b *cloudAPIBackend) Resolve(ctx context.Context, kind, value string) (string, error) {
	switch kind {
	case "cluster":
		if strings.HasPrefix(value, "cluster-") {
			return value, nil
		}
		if b.config != nil {
			if c, err := b.config.GetCluster(value); err == nil && c.XID != "" {
				return c.XID, nil
			}
		}
		clusters, err := b.client.ListClusters(ctx)
		if err != nil {
			return "", fmt.Errorf("look up cluster %q: %w", value, err)
		}
		var matches []string
		for _, c := range clusters {
			if c.Name == value {
				matches = append(matches, c.XID)
			}
		}
		switch len(matches) {
		case 1:
			return matches[0], nil
		case 0:
			return "", fmt.Errorf("no cluster named %q here or in cloud; see 'miren cluster available'", value)
		default:
			return "", fmt.Errorf("%q names %d clusters in cloud; use the cluster ID: %s", value, len(matches), strings.Join(matches, ", "))
		}
	case "organization":
		if strings.HasPrefix(value, "org-") {
			return value, nil
		}
		clusters, err := b.client.ListClusters(ctx)
		if err != nil {
			return "", fmt.Errorf("look up organization %q: %w", value, err)
		}
		for _, c := range clusters {
			if c.OrganizationName == value {
				return c.OrganizationXID, nil
			}
		}
		return "", fmt.Errorf("no organization named %q among your clusters; use the org ID", value)
	}
	// A resolver this CLI doesn't know: pass the value through and let cloud
	// judge it, rather than refusing something that may already be an ID.
	return value, nil
}

// CloudAPIRaw is the escape hatch: any method, any path, the body as given.
func CloudAPIRaw(ctx *Context, opts struct {
	Method   string `position:"0" usage:"HTTP method" required:"true"`
	Path     string `position:"1" usage:"Path, relative to /api/v2 unless it starts with /api/" required:"true"`
	Data     string `short:"d" long:"data" description:"Request body; @file reads it from a file, @- from stdin"`
	Identity string `short:"i" long:"identity" description:"Cloud identity to use"`
}) error {
	config, err := clientconfig.LoadConfig()
	if err != nil && !errors.Is(err, clientconfig.ErrNoConfig) {
		return err
	}
	backend, err := connectCloudAPI(config, opts.Identity)
	if err != nil {
		return err
	}
	path := opts.Path
	if !strings.HasPrefix(path, "/api/") {
		path = "/api/v2/" + strings.TrimPrefix(path, "/")
	}
	var query url.Values
	if p, q, ok := strings.Cut(path, "?"); ok {
		path = p
		if query, err = url.ParseQuery(q); err != nil {
			return err
		}
	}
	var body []byte
	switch {
	case opts.Data == "@-":
		body, err = io.ReadAll(os.Stdin)
	case strings.HasPrefix(opts.Data, "@"):
		body, err = os.ReadFile(opts.Data[1:])
	case opts.Data != "":
		body = []byte(opts.Data)
	}
	if err != nil {
		return err
	}
	method := strings.ToUpper(opts.Method)
	contentType := "application/json"
	if method == "PATCH" {
		// v2's PATCHes are JSON merge patches.
		contentType = "application/merge-patch+json"
	}
	status, resp, err := backend.Do(ctx, method, path, query, contentType, body)
	if err != nil {
		return err
	}
	out := os.Stdout
	if status >= 300 {
		out = os.Stderr
	}
	fmt.Fprintln(out, strings.TrimSpace(string(resp)))
	if status >= 300 {
		return ErrExitCode(1)
	}
	return nil
}

// CloudAPIRefresh fetches the spec now rather than when the cache ages out.
func CloudAPIRefresh(ctx *Context, opts struct{}) error {
	engine, err := cloudAPIEngine(ctx, true)
	if err != nil {
		return err
	}
	ctx.Completed("%d commands across %d resources", len(engine.Spec.Ops), len(engine.Resources()))
	return nil
}
