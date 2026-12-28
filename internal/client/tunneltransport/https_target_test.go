package tunneltransport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	clientcfg "github.com/amalshaji/portr/internal/clientconfig"
)

func httpsTunnelClient(roots *x509.CertPool) *Client {
	return &Client{
		config: clientcfg.ClientConfig{Tunnel: clientcfg.Tunnel{
			Name: "test", Subdomain: "test", Port: 3000, Scheme: "https",
		}},
		localRootCAs: roots,
	}
}

func certPoolFor(server *httptest.Server) *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	return pool
}

func TestHTTPSTargetForwardsOverTLS(t *testing.T) {
	received := make(chan string, 1)
	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.Host
		_, _ = w.Write([]byte("ok"))
	}))
	defer backend.Close()

	client := httpsTunnelClient(certPoolFor(backend))
	defer client.closeLocalTransport()
	response := runRawRequest(t, client, strings.TrimPrefix(backend.URL, "https://"),
		"GET / HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n")

	if !strings.HasPrefix(response, "HTTP/1.1 200 OK") || !strings.HasSuffix(response, "ok") {
		t.Fatalf("unexpected response %q", response)
	}
	select {
	case host := <-received:
		if host != "test.example" {
			t.Fatalf("expected the public host to pass through, got %q", host)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("backend did not receive a request")
	}
}

func TestHTTPSTargetRejectsUntrustedCertificate(t *testing.T) {
	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer backend.Close()

	client := httpsTunnelClient(x509.NewCertPool())
	defer client.closeLocalTransport()
	response := runRawRequest(t, client, strings.TrimPrefix(backend.URL, "https://"),
		"GET / HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n")

	assertLocalError(t, response, "local-tls-error")
}

func assertLocalError(t *testing.T, response, reason string) {
	t.Helper()
	if !strings.HasPrefix(response, "HTTP/1.1 503") || !strings.Contains(response, "X-Portr-Error-Reason: "+reason) {
		t.Fatalf("expected %s 503, got %q", reason, response)
	}
}

func TestHTTPSTargetReportsPlainHTTPServerAsTLSError(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer backend.Close()

	client := httpsTunnelClient(nil)
	defer client.closeLocalTransport()
	response := runRawRequest(t, client, strings.TrimPrefix(backend.URL, "http://"),
		"GET / HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n")

	assertLocalError(t, response, "local-tls-error")
}

// alertingTLSConfig makes the server reject every handshake with an alert.
func alertingTLSConfig() *tls.Config {
	return &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		return nil, errors.New("handshake refused")
	}}
}

func TestHTTPSTargetReportsServerAlertAsTLSError(t *testing.T) {
	backend := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	backend.TLS = alertingTLSConfig()
	backend.StartTLS()
	defer backend.Close()

	client := httpsTunnelClient(nil)
	defer client.closeLocalTransport()
	response := runRawRequest(t, client, strings.TrimPrefix(backend.URL, "https://"),
		"GET / HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n")

	assertLocalError(t, response, "local-tls-error")
}

func TestHTTPSTargetUnreachableIsNotOnline(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	endpoint := listener.Addr().String()
	_ = listener.Close()

	client := httpsTunnelClient(nil)
	defer client.closeLocalTransport()
	response := runRawRequest(t, client, endpoint,
		"GET / HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n")

	assertLocalError(t, response, "local-server-not-online")
}

func TestWebSocketUpgradeReportsUntrustedCertificate(t *testing.T) {
	certSource := httptest.NewTLSServer(http.NotFoundHandler())
	certSource.Close()

	rawListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	listener := tls.NewListener(rawListener, &tls.Config{Certificates: certSource.TLS.Certificates})
	t.Cleanup(func() { _ = listener.Close() })
	go serveWebSocketEcho(listener, make(chan string, 1))

	client := httpsTunnelClient(x509.NewCertPool())
	response := runRawRequest(t, client, rawListener.Addr().String(), strings.Join([]string{
		"GET /ws HTTP/1.1",
		"Host: test.example",
		"Connection: Upgrade",
		"Upgrade: websocket",
		"Sec-WebSocket-Version: 13",
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==",
		"",
		"",
	}, "\r\n"))

	assertLocalError(t, response, "local-tls-error")
}

func TestWebSocketUpgradeReportsServerAlert(t *testing.T) {
	rawListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	listener := tls.NewListener(rawListener, alertingTLSConfig())
	t.Cleanup(func() { _ = listener.Close() })
	go serveWebSocketEcho(listener, make(chan string, 1))

	client := httpsTunnelClient(nil)
	response := runRawRequest(t, client, rawListener.Addr().String(), strings.Join([]string{
		"GET /ws HTTP/1.1",
		"Host: test.example",
		"Connection: Upgrade",
		"Upgrade: websocket",
		"Sec-WebSocket-Version: 13",
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==",
		"",
		"",
	}, "\r\n"))

	assertLocalError(t, response, "local-tls-error")
}

func TestHTTPSTargetSendsTargetHostAsSNI(t *testing.T) {
	serverNames := make(chan string, 1)
	backend := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	backend.TLS = &tls.Config{GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		select {
		case serverNames <- hello.ServerName:
		default:
		}
		return nil, nil
	}}
	backend.StartTLS()
	defer backend.Close()

	_, port, err := net.SplitHostPort(strings.TrimPrefix(backend.URL, "https://"))
	if err != nil {
		t.Fatal(err)
	}
	client := httpsTunnelClient(certPoolFor(backend))
	defer client.closeLocalTransport()
	// The test certificate does not cover localhost, so the handshake fails
	// after the ClientHello; only the SNI it carried matters here.
	runRawRequest(t, client, net.JoinHostPort("localhost", port),
		"GET / HTTP/1.1\r\nHost: test.example\r\nConnection: close\r\n\r\n")

	select {
	case name := <-serverNames:
		if name != "localhost" {
			t.Fatalf("expected SNI localhost, got %q", name)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("backend did not receive a ClientHello")
	}
}

func TestWebSocketUpgradeOverTLS(t *testing.T) {
	certSource := httptest.NewTLSServer(http.NotFoundHandler())
	certSource.Close()

	rawListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	listener := tls.NewListener(rawListener, &tls.Config{Certificates: certSource.TLS.Certificates})
	t.Cleanup(func() { _ = listener.Close() })
	received := make(chan string, 1)
	go serveWebSocketEcho(listener, received)

	client := httpsTunnelClient(certPoolFor(certSource))

	request := strings.Join([]string{
		"GET /ws HTTP/1.1",
		"Host: test.example",
		"Connection: Upgrade",
		"Upgrade: websocket",
		"Sec-WebSocket-Version: 13",
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==",
		"",
		"",
	}, "\r\n")
	response := runRawRequest(t, client, rawListener.Addr().String(), request)

	if !strings.HasPrefix(response, "HTTP/1.1 101") {
		t.Fatalf("expected 101 over TLS, got %q", response)
	}
	select {
	case host := <-received:
		if host != "test.example" {
			t.Fatalf("expected the public host to pass through, got %q", host)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("local server did not receive a handshake")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("shutdown tunnel client: %v", err)
	}
}

func TestLocalTransportBoundsTLSHandshake(t *testing.T) {
	client := httpsTunnelClient(nil)
	defer client.closeLocalTransport()
	if timeout := client.localHTTPTransport(localTarget{"https", "localhost:443"}).TLSHandshakeTimeout; timeout != 10*time.Second {
		t.Fatalf("expected a 10s TLS handshake timeout, got %v", timeout)
	}
}
