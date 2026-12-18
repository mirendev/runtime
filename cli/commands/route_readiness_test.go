package commands

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func stepStates(steps []readinessStep) map[string]readinessState {
	out := map[string]readinessState{}
	for _, s := range steps {
		out[s.Key] = s.State
	}
	return out
}

func readinessDetail(steps []readinessStep, key string) string {
	for _, s := range steps {
		if s.Key == key {
			return s.Detail
		}
	}
	return ""
}

var readinessNow = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func TestHostReadinessMirenNameNotResolving(t *testing.T) {
	steps := hostReadiness("shop.miren.app", "shop", hostProbe{DNSError: "no such host"}, appReading{Known: true, Deployed: true, Health: "healthy"}, readinessNow)
	require.Equal(t, map[string]readinessState{
		"route": readinessPass, "claim": readinessUnknown, "dns": readinessFail, "tls": readinessWaiting, "app": readinessPass,
	}, stepStates(steps))
	require.Contains(t, readinessDetail(steps, "claim"), "claim this name under Subdomains")
	require.Contains(t, readinessDetail(steps, "dns"), "within a few minutes of being assigned")
	require.False(t, hostIsLive(steps))
}

func TestHostReadinessCustomDomainNotResolving(t *testing.T) {
	steps := hostReadiness("shop.example.com", "shop", hostProbe{}, appReading{}, readinessNow)
	require.Equal(t, readinessSkip, stepStates(steps)["claim"])
	require.Contains(t, readinessDetail(steps, "dns"), "Point a CNAME for it at your cluster. DNS changes can take up to an hour")
	require.Equal(t, readinessWaiting, stepStates(steps)["app"])

	private := hostReadiness("shop.example.com", "shop", hostProbe{NonPublic: 1}, appReading{}, readinessNow)
	require.Contains(t, readinessDetail(private, "dns"), "Only resolves to private addresses")
}

func TestHostReadinessCertificatePending(t *testing.T) {
	probe := hostProbe{Addresses: []string{"203.0.113.7"}, CNAME: "c1.miren.cloud", HTTPS: []tlsProbe{{Address: "203.0.113.7", Reachable: true, MirenFallback: true}}}
	steps := hostReadiness("shop.miren.app", "shop", probe, appReading{Known: true, Deployed: true, Health: "idle", ScalingMode: "auto"}, readinessNow)
	require.Equal(t, map[string]readinessState{
		"route": readinessPass, "claim": readinessPass, "dns": readinessPass, "tls": readinessFail, "app": readinessPass,
	}, stepStates(steps))
	require.Equal(t, "Resolves to 203.0.113.7 via c1.miren.cloud.", readinessDetail(steps, "dns"))
	require.Contains(t, readinessDetail(steps, "tls"), "usually takes a minute or two")
}

func TestHostReadinessTLSFailures(t *testing.T) {
	resolved := func(h ...tlsProbe) hostProbe { return hostProbe{Addresses: []string{"203.0.113.7"}, HTTPS: h} }
	tlsDetail := func(p hostProbe) string {
		return readinessDetail(hostReadiness("shop.example.com", "shop", p, appReading{}, readinessNow), "tls")
	}

	require.Equal(t, "Nothing answered on port 443 at the addresses this name resolves to.", tlsDetail(resolved(tlsProbe{Error: "connection refused"})))
	require.Contains(t, tlsDetail(resolved(tlsProbe{Reachable: true, Expired: true, NotAfter: readinessNow.Add(-48 * time.Hour)})), "expired on 2026-12-16")
	require.Contains(t, tlsDetail(resolved(tlsProbe{Reachable: true, VerifyError: "x509: certificate is valid for other.example"})),
		"not valid for this name (x509: certificate is valid for other.example)")
	require.Equal(t, "Valid, issued by CN=R11, 30 days left.",
		tlsDetail(resolved(tlsProbe{Reachable: true, Valid: true, Issuer: "CN=R11", NotAfter: readinessNow.Add(30*24*time.Hour + time.Hour)})))
}

func TestHostReadinessApp(t *testing.T) {
	for _, tc := range []struct {
		reading appReading
		state   readinessState
		detail  string
	}{
		{appReading{}, readinessWaiting, "has not reported its health yet"},
		{appReading{Known: true}, readinessFail, "no active version"},
		{appReading{Known: true, Deployed: true, Health: "healthy"}, readinessPass, "shop is healthy."},
		{appReading{Known: true, Deployed: true, Health: "starting"}, readinessWaiting, "shop is starting."},
		{appReading{Known: true, Deployed: true, Health: "crashed"}, readinessFail, "shop is crashed. Check its deployments and logs."},
		{appReading{Known: true, Deployed: true, Health: "idle", ScalingMode: "auto"}, readinessPass, "starts on the first request"},
		{appReading{Known: true, Deployed: true, Health: "idle", ScalingMode: "fixed"}, readinessFail, "fixed scaling at 0 instances"},
		{appReading{Known: true, Deployed: true, Health: "idle"}, readinessWaiting, "depends on its scaling mode"},
	} {
		step := appReadiness("shop", tc.reading)
		require.Equal(t, tc.state, step.State, tc.reading)
		require.Contains(t, step.Detail, tc.detail)
	}
}

func TestHostIsLive(t *testing.T) {
	probe := hostProbe{Addresses: []string{"203.0.113.7"}, HTTPS: []tlsProbe{{Reachable: true, Valid: true, NotAfter: readinessNow.Add(time.Hour)}}}
	steps := hostReadiness("shop.example.com", "shop", probe, appReading{Known: true, Deployed: true, Health: "healthy"}, readinessNow)
	require.True(t, hostIsLive(steps))
	require.Empty(t, renderReadinessSteps(steps, true))
}

func TestIsMirenName(t *testing.T) {
	require.True(t, isMirenName("shop.miren.app"))
	require.True(t, isMirenName("API.Shop.run.garden."))
	require.False(t, isMirenName("miren.app"))
	require.False(t, isMirenName("shop.notmiren.app"))
}

type fakeResolver struct {
	addrs []netip.Addr
	cname string
	err   error
}

func (f fakeResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return f.addrs, f.err
}

func (f fakeResolver) LookupCNAME(_ context.Context, host string) (string, error) {
	if f.cname == "" {
		return host, nil
	}
	return f.cname, nil
}

func selfSignedCert(t *testing.T, org string, names ...string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{Organization: []string{org}},
		NotBefore:             readinessNow.Add(-time.Hour),
		NotAfter:              readinessNow.Add(90 * 24 * time.Hour),
		DNSNames:              names,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	leaf, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

func probeLocalTLS(t *testing.T, host string, cert tls.Certificate, roots *x509.CertPool) hostProbe {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	require.NoError(t, err)
	httpsPort, err := strconv.Atoi(port)
	require.NoError(t, err)

	c := &hostChecker{
		resolver:  fakeResolver{addrs: []netip.Addr{netip.MustParseAddr("127.0.0.1")}, cname: "c1.miren.cloud."},
		httpsPort: httpsPort,
		dialable:  func(netip.Addr) bool { return true },
		roots:     roots,
		now:       func() time.Time { return readinessNow },
	}
	return c.probe(t.Context(), host)
}

func TestHostCheckerValidCertificate(t *testing.T) {
	cert := selfSignedCert(t, "Test CA", "shop.example.com")
	roots := x509.NewCertPool()
	roots.AddCert(cert.Leaf)

	probe := probeLocalTLS(t, "shop.example.com", cert, roots)
	require.Equal(t, []string{"127.0.0.1"}, probe.Addresses)
	require.Equal(t, "c1.miren.cloud", probe.CNAME)
	require.Len(t, probe.HTTPS, 1)
	require.True(t, probe.HTTPS[0].Valid, probe.HTTPS[0].VerifyError)
	require.False(t, probe.HTTPS[0].MirenFallback)
}

func TestHostCheckerMirenFallback(t *testing.T) {
	probe := probeLocalTLS(t, "shop.example.com", selfSignedCert(t, mirenFallbackOrg), nil)
	require.Len(t, probe.HTTPS, 1)
	require.True(t, probe.HTTPS[0].Reachable)
	require.False(t, probe.HTTPS[0].Valid)
	require.True(t, probe.HTTPS[0].MirenFallback)
}

func TestHostCheckerPrivateAddresses(t *testing.T) {
	c := &hostChecker{
		resolver:  fakeResolver{addrs: []netip.Addr{netip.MustParseAddr("10.0.0.5"), netip.MustParseAddr("100.64.1.1")}},
		httpsPort: 1,
		dialable:  isPubliclyRoutable,
		now:       func() time.Time { return readinessNow },
	}
	probe := c.probe(t.Context(), "shop.example.com")
	require.Empty(t, probe.Addresses)
	require.Equal(t, 2, probe.NonPublic)
	require.Empty(t, probe.HTTPS)
}

func TestHostCheckerNoSuchHost(t *testing.T) {
	c := &hostChecker{
		resolver: fakeResolver{err: &net.DNSError{Err: "no such host", Name: "shop.example.com", IsNotFound: true}},
		dialable: isPubliclyRoutable,
		now:      func() time.Time { return readinessNow },
	}
	probe := c.probe(t.Context(), "shop.example.com")
	require.Equal(t, "no such host", probe.DNSError)
	require.Empty(t, probe.Addresses)
}

func TestHostCheckerWrongName(t *testing.T) {
	cert := selfSignedCert(t, "Test CA", "other.example.com")
	roots := x509.NewCertPool()
	roots.AddCert(cert.Leaf)

	probe := probeLocalTLS(t, "shop.example.com", cert, roots)
	require.Len(t, probe.HTTPS, 1)
	require.True(t, probe.HTTPS[0].Reachable)
	require.False(t, probe.HTTPS[0].Valid)
	require.False(t, probe.HTTPS[0].MirenFallback)
	require.Contains(t, probe.HTTPS[0].VerifyError, "other.example.com")
	require.NotEmpty(t, probe.HTTPS[0].Issuer)
}
