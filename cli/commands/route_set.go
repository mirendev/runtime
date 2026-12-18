package commands

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"miren.dev/runtime/api/ingress"
	"miren.dev/runtime/api/ingress/ingress_v1alpha"
	"miren.dev/runtime/pkg/ui"
)

type RouteSetOptions struct {
	Host    string `position:"0" usage:"Hostname for the route (e.g., example.com or *.example.com)" required:"true"`
	AppName string `position:"1" usage:"Deprecated: use --app instead"`
	Service string `long:"service" description:"HTTP-capable app service to route to" default:"web"`
	AppCentric
}

func (o *RouteSetOptions) Validate(flags *GlobalFlags) error {
	if o.AppName != "" {
		if o.App != "" && o.App != o.AppName {
			return fmt.Errorf("positional app %q disagrees with --app or MIREN_APP %q", o.AppName, o.App)
		}
		o.App = o.AppName
	}
	if err := o.AppCentric.Validate(flags); err != nil {
		return err
	}
	if o.AppName != "" {
		// Sandbox-injected app variables must not replace an explicit argument.
		o.App = o.AppName
	}
	return nil
}

func RouteSet(ctx *Context, opts RouteSetOptions) error {
	if opts.AppName != "" {
		fmt.Fprintln(os.Stderr, "Warning: the positional app in 'miren route set' is deprecated; use --app instead.")
	}
	if opts.Host == "" {
		return fmt.Errorf("route hostname is required")
	}

	if err := ingress.ValidateWildcardHost(opts.Host); err != nil {
		return err
	}

	appName := opts.App
	if appName == "" {
		appName = opts.AppName
	}
	if appName == "" {
		return fmt.Errorf("app is required")
	}

	client, err := routeRPCClient(ctx)
	if err != nil {
		return err
	}

	routes := ingress_v1alpha.NewRoutesClient(client)
	_, err = routes.Set(ctx, opts.Host, appName, opts.Service)
	if err != nil {
		return err
	}

	ctx.Printf("Route set: %s → %s (%s)\n", opts.Host, appName, opts.Service)
	printRouteNextSteps(ctx, opts.Host, appName)
	return nil
}

// routeSetCheckLimit bounds the readiness check after `route set`, so an
// unreachable address delays the command by seconds rather than hanging it.
const routeSetCheckLimit = 8 * time.Second

// routeSetChecksHost says whether `route set` probes the hostname. The probe
// can take seconds, so only a person at a terminal pays for it; tests set it.
var routeSetChecksHost = ui.IsInteractive

// printRouteNextSteps says what is still missing before host serves app. The
// route is set either way, so a check that cannot finish only says so.
func printRouteNextSteps(ctx *Context, host, app string) {
	if !strings.HasPrefix(host, "*.") && !routeSetChecksHost() {
		ctx.Printf("%s\n", ui.NewHint(fmt.Sprintf("See what's left before it goes live with 'miren route check %s'.", host)).Render())
		return
	}
	if strings.HasPrefix(host, "*.") {
		ctx.Printf("\n%s\n", ui.NewHint(fmt.Sprintf(
			"Each name under %s needs DNS pointing at your cluster, such as a wildcard CNAME. The cluster requests a certificate per name, usually within a minute or two of its first visit. Check one with 'miren route check <name>'.",
			host)).Render())
		return
	}

	probeCtx, cancel := context.WithTimeout(ctx, routeSetCheckLimit)
	defer cancel()
	steps := hostReadiness(host, app, probeHost(probeCtx, host), readAppHealth(ctx, app), time.Now())

	if hostIsLive(steps) {
		ctx.Printf("\n%s is live: https://%s\n", host, host)
		return
	}
	ctx.Printf("\nWhat's left before %s is live:\n%s", host, renderReadinessSteps(steps, true))
	ctx.Printf("\n%s\n", ui.NewHint(fmt.Sprintf("Check again with 'miren route check %s'.", host)).Render())
}
