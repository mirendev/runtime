package httpingress

import (
	"bufio"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"miren.dev/runtime/api/ingress/ingress_v1alpha"
	"miren.dev/runtime/pkg/entity"
	"miren.dev/runtime/pkg/httputil"
	"miren.dev/runtime/pkg/waf"
)

func newTestWAFServer() *Server {
	return &Server{
		Log:             slog.Default(),
		wafEngine:       waf.NewEngine(slog.Default()),
		wafProfileCache: make(map[entity.Id]*wafProfileEntry),
	}
}

func newTestRoute(profileID entity.Id, level int, s *Server) *ingress_v1alpha.HttpRoute {
	if level > 0 {
		s.wafProfileCache[profileID] = &wafProfileEntry{
			paranoiaLevel: level,
			fetchedAt:     time.Now(),
		}
	}
	return &ingress_v1alpha.HttpRoute{WafProfile: profileID}
}

func TestWafMiddlewareDisabledWhenNoProfile(t *testing.T) {
	s := newTestWAFServer()

	route := &ingress_v1alpha.HttpRoute{}
	called := false
	next := func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}

	handler := s.wafMiddleware(route, next)

	req := httptest.NewRequest("GET", "http://example.com/?id=1%20OR%201=1--", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	assert.True(t, called, "next handler should be called when WAF is disabled")
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestWafMiddlewareBlocksSQLInjection(t *testing.T) {
	s := newTestWAFServer()

	route := newTestRoute("waf-l1", 1, s)
	called := false
	next := func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}

	handler := s.wafMiddleware(route, next)

	req := httptest.NewRequest("GET", "http://example.com/?id=1%20OR%201=1--", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	assert.False(t, called, "next handler should not be called when WAF blocks")
	assert.Equal(t, http.StatusForbidden, rec.Code)
}

func TestWafMiddlewareBlocksXSS(t *testing.T) {
	s := newTestWAFServer()

	route := newTestRoute("waf-l1", 1, s)
	next := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}

	handler := s.wafMiddleware(route, next)

	req := httptest.NewRequest("GET", "http://example.com/?q=%3Cscript%3Ealert(1)%3C/script%3E", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusForbidden, rec.Code)
}

func TestWafMiddlewareAllowsCleanRequest(t *testing.T) {
	s := newTestWAFServer()

	route := newTestRoute("waf-l1", 1, s)
	next := func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	}

	handler := s.wafMiddleware(route, next)

	req := httptest.NewRequest("GET", "http://example.com/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "ok", rec.Body.String())
}

func TestWafMiddlewareRespectsParanoiaLevel(t *testing.T) {
	s := newTestWAFServer()

	for _, level := range []int{1, 2, 3, 4} {
		t.Run("level"+string(rune('0'+level)), func(t *testing.T) {
			profileID := entity.Id("waf-l" + string(rune('0'+level)))
			route := newTestRoute(profileID, level, s)
			next := func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			}

			handler := s.wafMiddleware(route, next)

			req := httptest.NewRequest("GET", "http://example.com/", nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusOK, rec.Code)

			req = httptest.NewRequest("GET", "http://example.com/?id=1%20OR%201=1--", nil)
			rec = httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusForbidden, rec.Code)
		})
	}
}

func TestWafMiddlewareZeroLevelProfile(t *testing.T) {
	s := newTestWAFServer()

	profileID := entity.Id("waf-zero")
	s.wafProfileCache[profileID] = &wafProfileEntry{
		paranoiaLevel: 0,
		fetchedAt:     time.Now(),
	}

	route := &ingress_v1alpha.HttpRoute{WafProfile: profileID}
	called := false
	next := func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}

	handler := s.wafMiddleware(route, next)

	req := httptest.NewRequest("GET", "http://example.com/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	assert.True(t, called, "zero-level profile should fail open")
}

// TestWafMiddlewareAllowsWebSocketUpgrade drives an upgrade through the same
// writer chain ServeHTTP builds: the ingress responseWriter, then the WAF, then
// the reverse proxy, which must hijack the client connection to tunnel it.
func TestWafMiddlewareAllowsWebSocketUpgrade(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, brw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Errorf("backend hijack: %v", err)
			return
		}
		defer conn.Close()
		brw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		brw.Flush()
		line, _ := brw.ReadString('\n')
		brw.WriteString("echo:" + line)
		brw.Flush()
	}))
	defer backend.Close()

	s := newTestWAFServer()
	route := newTestRoute("waf-l1", 1, s)
	proxy := &httputil.ReverseProxy{
		Director: func(out *http.Request) {
			out.URL.Scheme = "http"
			out.URL.Host = backend.Listener.Addr().String()
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			t.Errorf("proxy error: %v", err)
			w.WriteHeader(http.StatusBadGateway)
		},
	}
	handler := s.wafMiddleware(route, proxy.ServeHTTP)

	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(&responseWriter{ResponseWriter: w, statusCode: http.StatusOK}, r)
	}))
	defer front.Close()

	conn, err := net.Dial("tcp", front.Listener.Addr().String())
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(10*time.Second)))

	_, err = io.WriteString(conn, "GET /ws HTTP/1.1\r\nHost: example.com\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n"+
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n")
	require.NoError(t, err)

	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	require.NoError(t, err)
	require.Equal(t, http.StatusSwitchingProtocols, resp.StatusCode)

	_, err = io.WriteString(conn, "ping\n")
	require.NoError(t, err)
	reply, err := br.ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "echo:ping\n", reply)
}

// TestWafMiddlewareStreamsChunkedResponse checks that a streamed response behind
// the WAF keeps the backend's status and that flushes reach the client while the
// backend is still writing.
func TestWafMiddlewareStreamsChunkedResponse(t *testing.T) {
	release := make(chan struct{})
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusNotFound)
		// Send the status before any body, so the proxy's immediate flush lands
		// after its WriteHeader and before its first Write.
		http.NewResponseController(w).Flush()
		time.Sleep(50 * time.Millisecond)
		io.WriteString(w, "first\n")
		http.NewResponseController(w).Flush()
		<-release
		io.WriteString(w, "second\n")
	}))
	defer backend.Close()
	defer close(release)

	s := newTestWAFServer()
	route := newTestRoute("waf-l1", 1, s)
	proxy := &httputil.ReverseProxy{
		Director: func(out *http.Request) {
			out.URL.Scheme = "http"
			out.URL.Host = backend.Listener.Addr().String()
		},
	}
	handler := s.wafMiddleware(route, proxy.ServeHTTP)

	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(&responseWriter{ResponseWriter: w, statusCode: http.StatusOK}, r)
	}))
	defer front.Close()

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(front.URL + "/events")
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)

	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	require.NoError(t, err, "first chunk should arrive before the backend finishes")
	assert.Equal(t, "first\n", line)
}

func TestWafEngineInitialized(t *testing.T) {
	s := newTestWAFServer()
	require.NotNil(t, s.wafEngine)
}
