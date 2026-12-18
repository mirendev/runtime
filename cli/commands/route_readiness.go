package commands

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"miren.dev/runtime/api/app/app_v1alpha"
)

// A hostname serves its app only once every step of a chain holds: the route,
// the Miren name claim, DNS, a TLS certificate, and a healthy app. A visitor
// sees nothing until then, and nothing says which step is missing, so `route
// set` and `route check` walk the chain (MIR-2306).
//
// The rules and wording mirror Miren Cloud's per-route check
// (web/src/utils/hostReadiness.ts in mirendev/cloud) so both places say the
// same thing. The difference is the vantage point: Cloud probes from its own
// network and knows claims, while the CLI probes from the user's machine and
// can only infer a claim from DNS.

type readinessState string

const (
	readinessPass    readinessState = "pass"
	readinessFail    readinessState = "fail"
	readinessSkip    readinessState = "skip"
	readinessWaiting readinessState = "waiting"
	// readinessUnknown is a step the CLI cannot check, only advise on.
	readinessUnknown readinessState = "unknown"
)

type readinessStep struct {
	Key    string         `json:"key"`
	Label  string         `json:"label"`
	State  readinessState `json:"state"`
	Detail string         `json:"detail"`
}

// mirenBaseDomains are the domains Miren Cloud hands out names under
// (cloud's subdomain_base_domains table). A name under one has to be claimed
// and assigned to a cluster before Miren publishes DNS for it.
var mirenBaseDomains = []string{"miren.app", "run.garden"}

func isMirenName(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	for _, d := range mirenBaseDomains {
		if strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// hostProbe is what a visitor resolving and dialing the host would see.
type hostProbe struct {
	CNAME     string     `json:"cname,omitempty"`
	Addresses []string   `json:"addresses"`
	NonPublic int        `json:"non_public_addresses,omitempty"`
	DNSError  string     `json:"dns_error,omitempty"`
	HTTPS     []tlsProbe `json:"https,omitempty"`
}

type tlsProbe struct {
	Address     string    `json:"address"`
	Reachable   bool      `json:"reachable"`
	Error       string    `json:"error,omitempty"`
	Valid       bool      `json:"valid"`
	VerifyError string    `json:"verify_error,omitempty"`
	Issuer      string    `json:"issuer,omitempty"`
	NotAfter    time.Time `json:"not_after,omitzero"`
	Expired     bool      `json:"expired,omitempty"`
	// MirenFallback means the runtime served its self-signed fallback, which
	// it does when it has no certificate for the name yet.
	MirenFallback bool `json:"miren_fallback_certificate,omitempty"`
}

func (p tlsProbe) daysRemaining(now time.Time) int {
	return int(p.NotAfter.Sub(now).Hours() / 24)
}

// mirenFallbackOrg is the Organization on the runtime's self-signed fallback
// certificate (components/autotls/selfsigned.go).
const mirenFallbackOrg = "Miren Dev"

const (
	maxProbedAddrs = 4
	probeDialLimit = 5 * time.Second
)

type hostResolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
	LookupCNAME(ctx context.Context, host string) (string, error)
}

type hostChecker struct {
	resolver  hostResolver
	httpsPort int
	// dialable says whether visitors could reach an address; tests widen it
	// to loopback.
	dialable func(netip.Addr) bool
	roots    *x509.CertPool // nil: the system roots
	now      func() time.Time
}

// probeHost is replaced in tests so commands never touch the network.
var probeHost = func(ctx context.Context, host string) hostProbe {
	return (&hostChecker{
		resolver:  net.DefaultResolver,
		httpsPort: 443,
		dialable:  isPubliclyRoutable,
		now:       time.Now,
	}).probe(ctx, host)
}

func (c *hostChecker) probe(ctx context.Context, host string) hostProbe {
	res := hostProbe{Addresses: []string{}}
	// Fully qualified, so resolv.conf search domains never apply.
	fqdn := strings.TrimSuffix(host, ".") + "."
	if cname, err := c.resolver.LookupCNAME(ctx, fqdn); err == nil {
		cname = strings.TrimSuffix(cname, ".")
		if !strings.EqualFold(cname, strings.TrimSuffix(host, ".")) {
			res.CNAME = cname
		}
	}
	addrs, err := c.resolver.LookupNetIP(ctx, "ip", fqdn)
	if err != nil {
		res.DNSError = dnsLookupError(err)
		return res
	}
	var public []netip.Addr
	for _, a := range addrs {
		if a = a.Unmap(); c.dialable(a) {
			public = append(public, a)
			res.Addresses = append(res.Addresses, a.String())
		} else {
			res.NonPublic++
		}
	}
	if len(public) > maxProbedAddrs {
		public = public[:maxProbedAddrs]
	}

	res.HTTPS = make([]tlsProbe, len(public))
	var wg sync.WaitGroup
	for i, a := range public {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res.HTTPS[i] = c.probeTLS(ctx, host, a)
		}()
	}
	wg.Wait()
	return res
}

func (c *hostChecker) probeTLS(ctx context.Context, host string, a netip.Addr) tlsProbe {
	out := tlsProbe{Address: a.String()}
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: probeDialLimit},
		Config: &tls.Config{
			ServerName: host,
			RootCAs:    c.roots,
			Time:       c.now,
			MinVersion: tls.VersionTLS12,
		},
	}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(a.String(), strconv.Itoa(c.httpsPort)))
	if err == nil {
		defer conn.Close() //nolint:errcheck
		out.Reachable = true
		out.Valid = true
		if certs := conn.(*tls.Conn).ConnectionState().PeerCertificates; len(certs) > 0 {
			c.describeLeaf(&out, certs[0])
		}
		return out
	}

	// A certificate that fails verification still came back from the
	// server: report what was wrong with it rather than a bare handshake
	// error, so "not issued yet" and "someone else answers" stay distinct.
	var invalid *tls.CertificateVerificationError
	if errors.As(err, &invalid) && len(invalid.UnverifiedCertificates) > 0 {
		out.Reachable = true
		out.VerifyError = invalid.Err.Error()
		c.describeLeaf(&out, invalid.UnverifiedCertificates[0])
		return out
	}
	out.Error = err.Error()
	return out
}

func (c *hostChecker) describeLeaf(out *tlsProbe, leaf *x509.Certificate) {
	out.Issuer = leaf.Issuer.String()
	out.NotAfter = leaf.NotAfter.UTC()
	out.Expired = !c.now().Before(leaf.NotAfter)
	out.MirenFallback = slices.Contains(leaf.Subject.Organization, mirenFallbackOrg) &&
		leaf.Issuer.String() == leaf.Subject.String()
}

func dnsLookupError(err error) string {
	var de *net.DNSError
	if errors.As(err, &de) {
		switch {
		case de.IsNotFound:
			return "no such host"
		case de.IsTimeout:
			return "DNS lookup timed out"
		}
		return de.Err
	}
	return err.Error()
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// isPubliclyRoutable reports whether a visitor on the internet could reach a.
func isPubliclyRoutable(a netip.Addr) bool {
	return a.IsGlobalUnicast() && !a.IsPrivate() && !cgnat.Contains(a)
}

// appReading is the app's health as the cluster reports it.
type appReading struct {
	// Known is false when the cluster could not say.
	Known bool
	// Deployed is false when the app has no active version.
	Deployed bool
	Health   string
	// ScalingMode is "auto" or "fixed", read only for an idle app: an idle
	// auto-scaled app starts on the next request, an idle fixed one never
	// does. Empty when it could not be read.
	ScalingMode string
}

func readAppHealth(ctx *Context, app string) appReading {
	cl, err := ctx.RPCClient(rpcAppStatus)
	if err != nil {
		return appReading{}
	}
	defer cl.Close()
	res, err := app_v1alpha.NewAppStatusClient(cl).AppInfo(ctx, app)
	if err != nil || !res.HasStatus() {
		return appReading{}
	}
	st := res.Status()
	if st.ActiveVersion() == "" {
		return appReading{Known: true}
	}
	if st.Health() == "" || st.Health() == "unknown" {
		return appReading{}
	}
	reading := appReading{Known: true, Deployed: true, Health: st.Health()}
	if reading.Health == "idle" {
		reading.ScalingMode, _ = appScalingMode(ctx, app)
	}
	return reading
}

// appScalingMode reads an app's scaling mode, "auto" or "fixed", from the
// app list: AppInfo's status does not carry it.
func appScalingMode(ctx *Context, app string) (string, bool) {
	cl, err := ctx.RPCClient("dev.miren.runtime/app")
	if err != nil {
		return "", false
	}
	defer cl.Close()
	res, err := app_v1alpha.NewCrudClient(cl).List(ctx)
	if err != nil {
		return "", false
	}
	for _, a := range res.Apps() {
		if a.Name() == app {
			return a.ScalingMode(), a.ScalingMode() != ""
		}
	}
	return "", false
}

// hostReadiness walks the chain for one exact hostname routed to app.
func hostReadiness(host, app string, probe hostProbe, reading appReading, now time.Time) []readinessStep {
	steps := []readinessStep{{
		Key: "route", Label: "Route set", State: readinessPass,
		Detail: fmt.Sprintf("The cluster routes %s to %s.", host, app),
	}}

	miren := isMirenName(host)
	resolves := len(probe.Addresses) > 0

	claim := readinessStep{Key: "claim", Label: "Name claimed"}
	switch {
	case !miren:
		claim.State, claim.Detail = readinessSkip, "A custom domain: there is no Miren name to claim."
	case resolves:
		// Miren publishes DNS for a name only once it is claimed and
		// assigned to a cluster.
		claim.State, claim.Detail = readinessPass, "Claimed and assigned to a cluster: Miren's DNS answers for it."
	default:
		claim.State = readinessUnknown
		claim.Detail = "If you haven't, claim this name under Subdomains in Miren Cloud and assign it to this cluster. Miren only routes names it knows are yours."
	}
	steps = append(steps, claim)

	dns := readinessStep{Key: "dns", Label: "DNS resolving"}
	switch {
	case resolves:
		dns.State = readinessPass
		dns.Detail = fmt.Sprintf("Resolves to %s", strings.Join(probe.Addresses, ", "))
		if probe.CNAME != "" {
			dns.Detail += " via " + probe.CNAME
		}
		dns.Detail += "."
	case miren:
		dns.State = readinessFail
		dns.Detail = "Not resolving yet. A newly claimed name usually resolves within a few minutes of being assigned."
	case probe.NonPublic > 0:
		dns.State = readinessFail
		dns.Detail = "Only resolves to private addresses, which visitors cannot reach. Point it at your cluster."
	default:
		dns.State = readinessFail
		dns.Detail = "Not resolving. Point a CNAME for it at your cluster. DNS changes can take up to an hour to reach everyone."
	}
	steps = append(steps, dns)

	steps = append(steps, tlsReadiness(probe, resolves, now))
	steps = append(steps, appReadiness(app, reading))
	return steps
}

func tlsReadiness(probe hostProbe, resolves bool, now time.Time) readinessStep {
	step := readinessStep{Key: "tls", Label: "TLS certificate", State: readinessFail}
	if !resolves {
		step.State = readinessWaiting
		step.Detail = "Waits on DNS: a certificate can only be issued once the name resolves."
		return step
	}
	for _, h := range probe.HTTPS {
		if h.Valid {
			step.State = readinessPass
			step.Detail = fmt.Sprintf("Valid, issued by %s, %d days left.", h.Issuer, h.daysRemaining(now))
			return step
		}
	}
	if slices.ContainsFunc(probe.HTTPS, func(h tlsProbe) bool { return h.MirenFallback }) {
		step.Detail = "Not been issued yet. The cluster requests one once DNS points at it, which usually takes a minute or two."
		return step
	}
	if !slices.ContainsFunc(probe.HTTPS, func(h tlsProbe) bool { return h.Reachable }) {
		step.Detail = "Nothing answered on port 443 at the addresses this name resolves to."
		return step
	}
	for _, h := range probe.HTTPS {
		if h.Expired {
			step.Detail = fmt.Sprintf("The certificate expired on %s. The cluster renews certificates itself, so its logs should say why it hasn't.", h.NotAfter.Format(time.DateOnly))
			return step
		}
	}
	reason := ""
	for _, h := range probe.HTTPS {
		if h.VerifyError != "" {
			reason = " (" + h.VerifyError + ")"
			break
		}
	}
	step.Detail = fmt.Sprintf("The certificate served is not valid for this name%s. Something other than your cluster may be answering for it.", reason)
	return step
}

func appReadiness(app string, reading appReading) readinessStep {
	step := readinessStep{Key: "app", Label: "App healthy"}
	switch {
	case !reading.Known:
		step.State = readinessWaiting
		step.Detail = fmt.Sprintf("%s has not reported its health yet. Check again once it has.", app)
	case !reading.Deployed:
		step.State = readinessFail
		step.Detail = fmt.Sprintf("%s has no active version. Deploy it with 'miren deploy'.", app)
	case reading.Health == "healthy" || reading.Health == "ready":
		step.State = readinessPass
		step.Detail = fmt.Sprintf("%s is %s.", app, reading.Health)
	case reading.Health == "idle" && reading.ScalingMode == "auto":
		step.State = readinessPass
		step.Detail = fmt.Sprintf("%s is idle and starts on the first request.", app)
	case reading.Health == "idle" && reading.ScalingMode == "fixed":
		step.State = readinessFail
		step.Detail = fmt.Sprintf("%s has fixed scaling at 0 instances, so nothing serves requests. Give it at least one instance.", app)
	case reading.Health == "idle":
		// Without the mode, an idle app might be held at zero: don't call
		// it live.
		step.State = readinessWaiting
		step.Detail = fmt.Sprintf("%s is idle. Whether a request starts it depends on its scaling mode, which its cluster does not report yet.", app)
	case reading.Health == "starting":
		step.State = readinessWaiting
		step.Detail = fmt.Sprintf("%s is starting.", app)
	default:
		step.State = readinessFail
		step.Detail = fmt.Sprintf("%s is %s. Check its deployments and logs.", app, reading.Health)
	}
	return step
}

// hostIsLive reports whether every step that applies holds.
func hostIsLive(steps []readinessStep) bool {
	for _, s := range steps {
		if s.State != readinessPass && s.State != readinessSkip {
			return false
		}
	}
	return true
}

// readinessMark is the one-character state shown before each step.
func readinessMark(s readinessState) string {
	switch s {
	case readinessPass:
		return "✓"
	case readinessFail:
		return "✗"
	case readinessSkip:
		return "–"
	case readinessUnknown:
		return "?"
	case readinessWaiting:
		return "…"
	}
	return "…"
}

func renderReadinessSteps(steps []readinessStep, onlyOpen bool) string {
	var b strings.Builder
	for _, s := range steps {
		if onlyOpen && (s.State == readinessPass || s.State == readinessSkip) {
			continue
		}
		fmt.Fprintf(&b, "  %s %-16s %s\n", readinessMark(s.State), s.Label, s.Detail)
	}
	return b.String()
}
