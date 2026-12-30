package proxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amalshaji/portr/internal/server/config"
)

func rootProxy(hosted bool) *Proxy {
	return New(&config.Config{
		Domain:       "app.portr.test",
		TunnelDomain: "tunnels.test:8001",
		Admin:        config.AdminConfig{Hosted: hosted},
	})
}

func TestRootOfSelfHostedServerShowsWhatItIs(t *testing.T) {
	p := rootProxy(false)
	for _, host := range []string{"tunnels.test:8001", "Tunnels.TEST:8001"} {
		response := ask(p, host, "/")
		body := response.Body.String()
		if response.Code != http.StatusOK || !strings.Contains(body, "This is a Portr tunnel server") || !strings.Contains(body, `href="https://portr.dev/docs"`) {
			t.Errorf("%s: %d %s", host, response.Code, body)
		}
		if strings.Contains(body, "portr http") || response.Header().Get("X-Portr-Error") != "" {
			t.Errorf("%s looks like an unused subdomain: %v %s", host, response.Header(), body)
		}
	}
	if response := ask(p, "tunnels.test:8001", "/webhook"); response.Code != http.StatusNotFound {
		t.Errorf("other path: %d", response.Code)
	}
	post := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{}"))
	post.Host = "tunnels.test:8001"
	w := httptest.NewRecorder()
	p.ServeHTTP(w, post)
	if w.Code != http.StatusNotFound {
		t.Errorf("post: %d", w.Code)
	}
}

func TestRootOfHostedServerRedirectsToTheWebsite(t *testing.T) {
	p := rootProxy(true)
	for _, path := range []string{"/", "/pricing?x=1"} {
		response := ask(p, "tunnels.test:8001", path)
		if response.Code != http.StatusFound || response.Header().Get("Location") != "https://portr.dev" {
			t.Errorf("%s: %d %v", path, response.Code, response.Header())
		}
	}
}

func TestUnusedSubdomainsKeepTheirPage(t *testing.T) {
	for _, hosted := range []bool{false, true} {
		response := ask(rootProxy(hosted), "demo.tunnels.test:8001", "/")
		if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "portr http 8000 -s demo<") {
			t.Errorf("hosted %v: %d %s", hosted, response.Code, response.Body)
		}
	}
}
