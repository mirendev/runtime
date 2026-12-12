package httpingress

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"miren.dev/runtime/api/ingress/ingress_v1alpha"
	"miren.dev/runtime/metrics"
	"miren.dev/runtime/pkg/entity"
	"miren.dev/runtime/pkg/waf"
)

// echoWebSocket sends every message back until the client closes.
func echoWebSocket(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept has already answered with an error status.
	}
	defer c.CloseNow()
	for {
		typ, msg, err := c.Read(r.Context())
		if err != nil {
			return
		}
		if err := c.Write(r.Context(), typ, msg); err != nil {
			return
		}
	}
}

// TestUpgradeRecordedWhenTunnelOpens checks that a websocket is measured and
// logged as a 101 while it is still open, and that closing it records nothing
// more.
func TestUpgradeRecordedWhenTunnelOpens(t *testing.T) {
	const wafProfile = entity.Id("waf-l1")

	tests := []struct {
		name       string
		wafProfile entity.Id
	}{
		{name: "no WAF"},
		{name: "behind a WAF", wafProfile: wafProfile},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			backend := httptest.NewServer(http.HandlerFunc(echoWebSocket))
			defer backend.Close()

			var sent strings.Builder
			metricsSink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(&sent, r.Body)
			}))
			defer metricsSink.Close()

			f := newTLSCheckFixture(t)
			_, err := f.inmem.Client.Create(ctx, "route", &ingress_v1alpha.HttpRoute{
				Host: "chat.example.com", App: f.appID, WafProfile: tt.wafProfile,
			})
			require.NoError(t, err)

			logs := &recordingLogWriter{}
			writer := metrics.NewVictoriaMetricsWriter(f.srv.Log, metricsSink.URL, 0)
			f.srv.aa = backendActivator{url: backend.URL}
			f.srv.wafEngine = waf.NewEngine(f.srv.Log)
			f.srv.wafProfileCache = map[entity.Id]*wafProfileEntry{wafProfile: {paranoiaLevel: 1, fetchedAt: time.Now()}}
			f.srv.logWriter = logs
			f.srv.httpMetrics = metrics.NewHTTPMetrics(f.srv.Log, writer, nil)

			served := make(chan struct{})
			front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(served)
				f.srv.ServeHTTP(w, r)
			}))
			defer front.Close()

			assertOneUpgrade := func(when string) {
				t.Helper()
				writer.Flush()
				var requests []string
				for line := range strings.Lines(sent.String()) {
					if strings.HasPrefix(line, "http_requests_total{") {
						requests = append(requests, line)
					}
				}
				if assert.Len(t, requests, 1, "request metrics %s", when) {
					assert.Contains(t, requests[0], `status="101"`)
				}
				if assert.Len(t, logs.entries, 1, "access log lines %s", when) {
					assert.Contains(t, logs.entries[0].Body, `status=101 method=GET path="/ws"`)
				}
			}

			c, _, err := websocket.Dial(ctx, front.URL+"/ws", &websocket.DialOptions{Host: "chat.example.com"})
			require.NoError(t, err)
			defer c.CloseNow()
			require.NoError(t, c.Write(ctx, websocket.MessageText, []byte("ping")))
			_, reply, err := c.Read(ctx)
			require.NoError(t, err)
			require.Equal(t, "ping", string(reply))
			assertOneUpgrade("while the websocket is open")

			require.NoError(t, c.Close(websocket.StatusNormalClosure, ""))
			select {
			case <-served:
			case <-ctx.Done():
				t.Fatal("ingress did not finish the request after the websocket closed")
			}
			assertOneUpgrade("after the websocket closed")
		})
	}
}
