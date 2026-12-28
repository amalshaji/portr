package clientconfig

import (
	"strings"
	"testing"

	"github.com/amalshaji/portr/internal/constants"
)

func routedTunnel(routes ...Route) *Tunnel {
	tunnel := &Tunnel{Subdomain: "app", Port: 3000, Routes: routes}
	tunnel.SetDefaults()
	return tunnel
}

func TestRouteForPicksLongestWholeSegmentMatch(t *testing.T) {
	tunnel := routedTunnel(
		Route{Path: "/api", Port: 8000},
		Route{Path: "/api/v2/", Port: 8002},
		Route{Path: "/auth", Port: 9000},
	)
	if err := tunnel.Validate(); err != nil {
		t.Fatalf("expected valid routes, got %v", err)
	}

	for path, want := range map[string]string{
		"/":             "",
		"*":             "",
		"/apiary":       "",
		"/API":          "",
		"/x/api":        "",
		"":              "",
		"/api/..":       "",
		"/api/../admin": "",
		"/x/../api/y":   "localhost:8000",
		"/api/v2/../v1": "localhost:8000",
		"/api":          "localhost:8000",
		"/api/":         "localhost:8000",
		"/api/v20":      "localhost:8000",
		"/api/v2":       "localhost:8002",
		"/api/v2/users": "localhost:8002",
		"/auth/login":   "localhost:9000",
	} {
		got := ""
		if route := tunnel.RouteFor(path); route != nil {
			got = route.GetLocalAddr()
		}
		if got != want {
			t.Errorf("%s: expected %q, got %q", path, want, got)
		}
	}
}

func TestValidateRejectsBadRoutes(t *testing.T) {
	for want, routes := range map[string][]Route{
		"must start with /":    {{Path: "api", Port: 8000}},
		"already served":       {{Path: "/", Port: 8000}},
		"plain path":           {{Path: "/api/*", Port: 8000}},
		`use "/admin"`:         {{Path: "/api/../admin", Port: 8000}},
		`use "/api/v2"`:        {{Path: "/api//v2", Port: 8000}},
		`use "/api"`:           {{Path: "/api/.", Port: 8000}},
		"duplicate route path": {{Path: "/api", Port: 8000}, {Path: "/api/", Port: 9000}},
		"port must be between": {{Path: "/api"}},
		"scheme must be":       {{Path: "/api", Port: 8000, Scheme: "ftp"}},
	} {
		err := routedTunnel(routes...).Validate()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("expected error containing %q, got %v", want, err)
		}
	}
}

func TestValidateRejectsRoutesOnTcpTunnel(t *testing.T) {
	tunnel := &Tunnel{Type: constants.Tcp, Port: 5432, Routes: []Route{{Path: "/api", Port: 8000}}}
	tunnel.SetDefaults()
	if err := tunnel.Validate(); err == nil || !strings.Contains(err.Error(), "only supported for http") {
		t.Fatalf("expected routes to be rejected on tcp, got %v", err)
	}
}

func TestValidateTemplateChecksRoutes(t *testing.T) {
	template := "tunnels:\n  - name: app\n    subdomain: app\n    port: 3000\n    routes:\n      - path: /api\n        port: "
	if err := ValidateTemplate(template + "8000\n"); err != nil {
		t.Fatalf("expected template with routes to be valid, got %v", err)
	}
	if err := ValidateTemplate(template + "0\n"); err == nil {
		t.Fatal("expected an invalid route port to be rejected")
	}
}
