package commands

import (
	"context"
	"fmt"
	"strings"
	"time"

	"miren.dev/runtime/api/ingress/ingress_v1alpha"
	"miren.dev/runtime/pkg/ui"
)

// routeCheckLimit bounds the whole outside-in check, DNS included.
const routeCheckLimit = 15 * time.Second

// RouteCheck walks one hostname through every step to going live: the CLI
// counterpart of the per-route check on Miren Cloud's app page.
func RouteCheck(ctx *Context, opts struct {
	Host string `position:"0" usage:"Hostname to check (e.g., shop.example.com)" required:"true"`
	FormatOptions
	ConfigCentric
}) error {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(opts.Host)), ".")
	if host == "" {
		return fmt.Errorf("a hostname is required")
	}
	if strings.Contains(host, "*") {
		return fmt.Errorf("%s is a wildcard: check one name under it, such as %s", host, strings.Replace(host, "*", "app", 1))
	}

	client, err := routeRPCClient(ctx)
	if err != nil {
		return err
	}
	route, err := lookupRouteForHost(ctx, ingress_v1alpha.NewRoutesClient(client), host)
	if err != nil {
		return err
	}
	app := route.App()

	probeCtx, cancel := context.WithTimeout(ctx, routeCheckLimit)
	defer cancel()
	probe := probeHost(probeCtx, host)
	steps := hostReadiness(host, app, probe, readAppHealth(ctx, app), time.Now())
	live := hostIsLive(steps)

	if opts.IsJSON() {
		type RouteCheckJSON struct {
			Host  string          `json:"host"`
			App   string          `json:"app"`
			Live  bool            `json:"live"`
			Steps []readinessStep `json:"steps"`
			Probe hostProbe       `json:"probe"`
		}
		return PrintJSON(RouteCheckJSON{Host: host, App: app, Live: live, Steps: steps, Probe: probe})
	}

	if live {
		ctx.Printf("%s is live: https://%s\n\n", host, host)
	} else {
		ctx.Printf("%s is not live yet\n\n", host)
	}
	ctx.Printf("%s", renderReadinessSteps(steps, false))
	ctx.Printf("\n%s\n", ui.NewHint("DNS and TLS are checked from this machine, so a recent DNS change may show here before it reaches everyone.").Render())
	return nil
}

// lookupRouteForHost finds the route that serves host the way ingress does:
// an exact route first, then a wildcard for its parent (see
// ingress.Client.LookupWithWildcard). Routes.Show only matches exactly.
func lookupRouteForHost(ctx *Context, routes *ingress_v1alpha.RoutesClient, host string) (*ingress_v1alpha.RouteInfo, error) {
	res, err := routes.Show(ctx, host, false)
	if err == nil {
		return res.Route(), nil
	}
	if !isRouteNotFound(err) {
		return nil, err
	}
	if idx := strings.Index(host, "."); idx > 0 {
		wild, werr := routes.Show(ctx, "*"+host[idx:], false)
		if werr == nil {
			return wild.Route(), nil
		}
		if !isRouteNotFound(werr) {
			return nil, werr
		}
	}
	return nil, fmt.Errorf("no route serves %s: set one with 'miren route set %s -a <app>'", host, host)
}

// isRouteNotFound matches the not-found errors of the routes service and its
// legacy fallback, which are plain errors rather than cond.ErrNotFound.
func isRouteNotFound(err error) bool {
	return strings.Contains(err.Error(), "route not found")
}
