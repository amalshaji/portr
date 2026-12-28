package proxy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/amalshaji/portr/internal/server/config"
)

type fakeDomain struct {
	teamID    uint
	subdomain string
}

type fakeDomains map[string]fakeDomain

func (d fakeDomains) Find(name string) (uint, string, bool) {
	found, ok := d[name]
	return found.teamID, found.subdomain, ok
}

func (d fakeDomains) MayHaveCertificate(_ context.Context, name string) (bool, error) {
	if name == "unknown.example.org" {
		return false, errors.New("no database")
	}
	_, ok := d[name]
	return ok, nil
}

func domainProxy() *Proxy {
	p := New(&config.Config{Domain: "app.portr.test", TunnelDomain: "tunnels.test", MaxHTTPRequests: 1})
	p.SetTunnelBackend(&fakeTunnelBackend{}) // team 1 has a tunnel on demo
	p.Domains = fakeDomains{
		"dev.customer.com":     {1, "demo"},
		"closed.customer.com":  {1, "closed"},
		"other.customer.com":   {2, "demo"},
		"empty.customer.com":   {1, ""},
		"app.portr.test":       {1, "demo"},
		"shop.tunnels.test":    {1, "demo"},
		"tunnels.test":         {1, "demo"},
		"xn--caf-dma.test.com": {1, "demo"},
	}
	return p
}

func ask(p *Proxy, host, path string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Host = host
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	p.ServeHTTP(w, r)
	return w
}

func TestCustomDomainsOpenTheirOwnTeamsTunnel(t *testing.T) {
	p := domainProxy()
	for host, want := range map[string]int{
		"demo.tunnels.test":    http.StatusAccepted,
		"dev.customer.com":     http.StatusAccepted,
		"DEV.customer.com.":    http.StatusAccepted,
		"dev.customer.com:443": http.StatusAccepted,
		"closed.customer.com":  http.StatusNotFound,
		"other.customer.com":   http.StatusNotFound, // the tunnel is another team's
		"empty.customer.com":   http.StatusNotFound,
		"x.dev.customer.com":   http.StatusNotFound,
		"shop.tunnels.test":    http.StatusNotFound, // Portr's own names come first
		"127.0.0.1:8001":       http.StatusNotFound,
	} {
		response := ask(p, host, "/")
		if response.Code != want {
			t.Errorf("%s: %d, want %d", host, response.Code, want)
		}
		if want == http.StatusNotFound && response.Header().Get("X-Portr-Error-Reason") != "unregistered-subdomain" {
			t.Errorf("%s: headers %v", host, response.Header())
		}
		if ping := ask(p, host, "/", "X-Portr-Ping-Request", "true"); (ping.Code == http.StatusOK) != (want == http.StatusAccepted) {
			t.Errorf("ping %s: %d", host, ping.Code)
		}
	}
	// Visitors do not learn which subdomain is behind the address.
	if body := ask(p, "closed.customer.com", "/").Body.String(); strings.Contains(body, "-s ") {
		t.Errorf("page shows a command: %s", body)
	}
}

func TestCustomDomainsShareTheTunnelsRequestLimit(t *testing.T) {
	p := domainProxy()
	release, ok := p.requests.Acquire("demo")
	if !ok {
		t.Fatal("limit reached too early")
	}
	if response := ask(p, "dev.customer.com", "/"); response.Code != http.StatusServiceUnavailable {
		t.Fatalf("over the limit: %d", response.Code)
	}
	release()
	if response := ask(p, "dev.customer.com", "/"); response.Code != http.StatusAccepted {
		t.Fatalf("under the limit: %d", response.Code)
	}
}

func TestCertificateCheck(t *testing.T) {
	p := domainProxy()
	path := func(name string) string { return CertificateCheckPath + "?domain=" + url.QueryEscape(name) }
	for name, want := range map[string]int{
		"dev.customer.com":     http.StatusOK,
		"Dev.Customer.com":     http.StatusOK,
		"closed.customer.com":  http.StatusOK,
		"xn--caf-dma.test.com": http.StatusOK,
		"customer.com":         http.StatusForbidden,
		"x.dev.customer.com":   http.StatusForbidden,
		"":                     http.StatusForbidden,
		"app.portr.test":       http.StatusForbidden,
		"tunnels.test":         http.StatusForbidden,
		"shop.tunnels.test":    http.StatusForbidden,
		"unknown.example.org":  http.StatusServiceUnavailable,
	} {
		for _, host := range []string{"127.0.0.1:8001", "portr:8001"} {
			if response := ask(p, host, path(name)); response.Code != want {
				t.Errorf("%q at %s: %d, want %d", name, host, response.Code, want)
			}
		}
	}

	delete(p.Domains.(fakeDomains), "app.portr.test")
	delete(p.Domains.(fakeDomains), "tunnels.test")
	// Visitors reach the app, or nothing, but never the check.
	for host, want := range map[string]int{
		"dev.customer.com": http.StatusAccepted, "demo.tunnels.test": http.StatusAccepted,
		"none.tunnels.test": http.StatusNotFound, "app.portr.test": http.StatusNotFound, "tunnels.test": http.StatusNotFound,
	} {
		if response := ask(p, host, path("dev.customer.com")); response.Code != want {
			t.Errorf("visitor at %s: %d, want %d", host, response.Code, want)
		}
	}
	if response := ask(p, "127.0.0.1:8001", path("dev.customer.com"), "X-Forwarded-For", "203.0.113.7"); response.Code != http.StatusNotFound {
		t.Errorf("visitor with a made-up host: %d", response.Code)
	}
	p.Domains = nil
	if response := ask(p, "127.0.0.1:8001", path("dev.customer.com")); response.Code != http.StatusNotFound {
		t.Errorf("server without custom domains: %d", response.Code)
	}
}
