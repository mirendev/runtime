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
	res, err := ingress_v1alpha.NewRoutesClient(client).Show(ctx, host, false)
	if err != nil {
		return fmt.Errorf("no route for %s: set one with 'miren route set %s -a <app>' (%w)", host, host, err)
	}
	app := res.Route().App()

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
