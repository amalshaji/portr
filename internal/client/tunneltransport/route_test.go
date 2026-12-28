package tunneltransport

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	clientcfg "github.com/amalshaji/portr/internal/clientconfig"
)

// startNamedBackend answers with its name and the path and Host it received.
func startNamedBackend(t *testing.T, name string) (addr string, opened *atomic.Int32) {
	t.Helper()
	opened = &atomic.Int32{}
	backend := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "[%s %s %s]", name, r.URL.RequestURI(), r.Host)
	}))
	backend.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			opened.Add(1)
		}
	}
	backend.Start()
	t.Cleanup(backend.Close)
	return backend.Listener.Addr().String(), opened
}

func routeTo(t *testing.T, path, addr string) clientcfg.Route {
	t.Helper()
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split %q: %v", addr, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("parse port %q: %v", portText, err)
	}
	return clientcfg.Route{Path: path, Host: host, Port: port}
}

func routedClient(t *testing.T, tunnel clientcfg.Tunnel) *Client {
	t.Helper()
	tunnel.Name, tunnel.Subdomain, tunnel.Port = "test", "test", 3000
	client := &Client{config: clientcfg.ClientConfig{Tunnel: tunnel}}
	t.Cleanup(client.closeLocalTransport)
	return client
}

func TestRoutesArePickedPerRequestOnOneStream(t *testing.T) {
	web, webOpened := startNamedBackend(t, "web")
	api, apiOpened := startNamedBackend(t, "api")
	client := routedClient(t, clientcfg.Tunnel{Routes: []clientcfg.Route{routeTo(t, "/api", api)}})

	response := runRawRequest(t, client, web,
		"GET /api/users?q=1 HTTP/1.1\r\nHost: test.example\r\n\r\n"+
			"GET /api?q=1 HTTP/1.1\r\nHost: test.example\r\n\r\n"+
			"GET /%61pi HTTP/1.1\r\nHost: test.example\r\n\r\n"+
			"GET /apiary HTTP/1.1\r\nHost: test.example\r\n\r\n"+
			"GET /api HTTP/1.1\r\nHost: test.example\r\n\r\n"+
			"GET / HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n")

	rest := response
	for _, want := range []string{
		"[api /api/users?q=1 test.example]",
		"[api /api?q=1 test.example]",
		"[api /%61pi test.example]",
		"[web /apiary test.example]",
		"[api /api test.example]",
		"[web / test.example]",
	} {
		_, after, found := strings.Cut(rest, want)
		if !found {
			t.Fatalf("expected %q in order, got %q", want, response)
		}
		rest = after
	}
	if web, api := webOpened.Load(), apiOpened.Load(); web != 1 || api != 1 {
		t.Fatalf("expected one reused connection per service, got web=%d api=%d", web, api)
	}
}

func TestDotSegmentsCannotEscapeRoute(t *testing.T) {
	api, apiOpened := startNamedBackend(t, "api")
	for _, path := range []string{"/ws/../admin", "/ws/%2e%2e/admin", "/ws/..%2Fadmin"} {
		web, _ := startNamedBackend(t, "web")
		client := routedClient(t, clientcfg.Tunnel{Routes: []clientcfg.Route{routeTo(t, "/ws", api)}})
		response := runRawRequest(t, client, web,
			"GET "+path+" HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n")
		if !strings.Contains(response, "[web "+path+" ") {
			t.Errorf("%s: expected the default service to get the unchanged path, got %q", path, response)
		}

		received := make(chan string, 1)
		upgrade := strings.Replace(websocketUpgradeRequest(""), "GET /ws ", "GET "+path+" ", 1)
		response = runRawRequest(t, client, startWebSocketEchoServer(t, received), upgrade)
		if !strings.HasPrefix(response, "HTTP/1.1 101") || len(received) != 1 {
			t.Errorf("%s: expected the default service to get the upgrade, got %q", path, response)
		}
	}
	if got := apiOpened.Load(); got != 0 {
		t.Fatalf("expected no connection to the routed service, got %d", got)
	}
}

func TestHostHeaderRewriteUsesRouteAddress(t *testing.T) {
	web, _ := startNamedBackend(t, "web")
	api, _ := startNamedBackend(t, "api")
	client := routedClient(t, clientcfg.Tunnel{
		HostHeader: clientcfg.HostHeaderRewrite,
		Routes:     []clientcfg.Route{routeTo(t, "/api", api)},
	})

	response := runRawRequest(t, client, web,
		"GET /api HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n")
	if !strings.Contains(response, "[api /api "+api+"]") {
		t.Fatalf("expected the route address as Host, got %q", response)
	}
}

func TestRouteToOfflineServiceLeavesOthersWorking(t *testing.T) {
	web, _ := startNamedBackend(t, "web")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	offline := listener.Addr().String()
	_ = listener.Close()
	client := routedClient(t, clientcfg.Tunnel{Routes: []clientcfg.Route{routeTo(t, "/api", offline)}})

	assertLocalError(t, runRawRequest(t, client, web,
		"GET /api HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n"), "local-server-not-online")
	response := runRawRequest(t, client, web,
		"GET / HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n")
	if !strings.Contains(response, "[web / test.example]") {
		t.Fatalf("expected the default service to answer, got %q", response)
	}
}

func TestBasicAuthCoversRoutes(t *testing.T) {
	web, webOpened := startNamedBackend(t, "web")
	api, apiOpened := startNamedBackend(t, "api")
	client := routedClient(t, clientcfg.Tunnel{
		BasicAuth: "admin:s3cret",
		Routes:    []clientcfg.Route{routeTo(t, "/api", api), routeTo(t, "/ws", api)},
	})

	for name, request := range map[string]string{
		"http":      "GET /api HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n",
		"websocket": websocketUpgradeRequest(""),
	} {
		if response := runGatedRequest(t, client, web, request); response.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: expected 401 on a routed path, got %d", name, response.StatusCode)
		}
	}
	if webOpened.Load() != 0 || apiOpened.Load() != 0 {
		t.Fatal("an unauthenticated request reached a local service")
	}
}

func TestHTTPSRouteOnHTTPTunnel(t *testing.T) {
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("[secure]"))
	}))
	defer secure.Close()
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: secure.TLS.Certificates})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	received := make(chan string, 1)
	go serveWebSocketEcho(listener, received)
	web, _ := startNamedBackend(t, "web")

	api, ws := routeTo(t, "/api", secure.Listener.Addr().String()), routeTo(t, "/ws", listener.Addr().String())
	api.Scheme, ws.Scheme = "https", "https"
	client := routedClient(t, clientcfg.Tunnel{Routes: []clientcfg.Route{api, ws}})
	client.localRootCAs = certPoolFor(secure)

	response := runRawRequest(t, client, web,
		"GET /api HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n")
	if !strings.Contains(response, "[secure]") {
		t.Fatalf("expected the https route to answer, got %q", response)
	}
	response = runRawRequest(t, client, web, websocketUpgradeRequest(""))
	if !strings.HasPrefix(response, "HTTP/1.1 101") {
		t.Fatalf("expected the upgrade to reach the https route, got %q", response)
	}
}

func TestCloseLocalTransportClosesEveryTarget(t *testing.T) {
	var open atomic.Int32
	start := func() string {
		backend := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		backend.Config.ConnState = func(_ net.Conn, state http.ConnState) {
			switch state {
			case http.StateNew:
				open.Add(1)
			case http.StateClosed:
				open.Add(-1)
			}
		}
		backend.Start()
		t.Cleanup(backend.Close)
		return backend.Listener.Addr().String()
	}
	web, api := start(), start()
	client := routedClient(t, clientcfg.Tunnel{Routes: []clientcfg.Route{routeTo(t, "/api", api)}})

	runRawRequest(t, client, web,
		"GET / HTTP/1.1\r\nHost: test.example\r\n\r\n"+
			"GET /api HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n")
	if got := open.Load(); got != 2 {
		t.Fatalf("expected one idle connection per service, got %d", got)
	}

	client.closeLocalTransport()
	for deadline := time.Now().Add(2 * time.Second); open.Load() != 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("expected idle connections to close, %d still open", open.Load())
		}
	}
}

func TestRouteSchemeIsIndependentOfTunnelScheme(t *testing.T) {
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("[secure]"))
	}))
	defer secure.Close()
	plain, _ := startNamedBackend(t, "plain")

	client := httpsTunnelClient(certPoolFor(secure))
	defer client.closeLocalTransport()
	client.config.Tunnel.Routes = []clientcfg.Route{routeTo(t, "/api", plain)}

	response := runRawRequest(t, client, secure.Listener.Addr().String(),
		"GET /api HTTP/1.1\r\nHost: test.example\r\n\r\n"+
			"GET / HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n")
	if !strings.Contains(response, "[plain /api") || !strings.Contains(response, "[secure]") {
		t.Fatalf("expected both services to answer, got %q", response)
	}
}
