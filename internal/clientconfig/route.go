package clientconfig

import (
	"fmt"
	"net"
	"path"
	"strconv"
	"strings"

	"github.com/amalshaji/portr/internal/constants"
)

type Route struct {
	Path   string `yaml:"path"`
	Host   string `yaml:"host"`
	Port   int    `yaml:"port"`
	Scheme string `yaml:"scheme"`
}

func (r *Route) setDefaults() {
	r.Path = strings.TrimSpace(r.Path)
	if r.Path != "/" {
		r.Path = strings.TrimRight(r.Path, "/")
	}
	if r.Host == "" {
		r.Host = "localhost"
	}
}

func (r *Route) GetLocalAddr() string {
	return net.JoinHostPort(r.Host, strconv.Itoa(r.Port))
}

func (r *Route) LocalScheme() string {
	return localScheme(r.Scheme)
}

func (r *Route) matches(requestPath string) bool {
	rest, ok := strings.CutPrefix(requestPath, r.Path)
	return ok && (rest == "" || rest[0] == '/')
}

func (t *Tunnel) RouteFor(requestPath string) *Route {
	requestPath = path.Clean(requestPath)
	var best *Route
	for i := range t.Routes {
		route := &t.Routes[i]
		if route.matches(requestPath) && (best == nil || len(route.Path) > len(best.Path)) {
			best = route
		}
	}
	return best
}

func (t *Tunnel) validateRoutes() error {
	if len(t.Routes) == 0 {
		return nil
	}
	if t.Type != constants.Http {
		return fmt.Errorf("routes are only supported for http tunnels")
	}

	seen := make(map[string]bool, len(t.Routes))
	for _, route := range t.Routes {
		switch {
		case !strings.HasPrefix(route.Path, "/"):
			return fmt.Errorf("route path %q must start with /", route.Path)
		case route.Path == "/":
			return fmt.Errorf("route path / is already served by the tunnel's port")
		case strings.ContainsAny(route.Path, "?#%*"):
			return fmt.Errorf("route path %q must be a plain path without ?, #, %% or *", route.Path)
		case route.Path != path.Clean(route.Path):
			return fmt.Errorf("route path %q would never match, use %q", route.Path, path.Clean(route.Path))
		case seen[route.Path]:
			return fmt.Errorf("duplicate route path %q", route.Path)
		case route.Port < 1 || route.Port > 65535:
			return fmt.Errorf("route %s: port must be between 1 and 65535", route.Path)
		}
		if err := validateScheme(route.Scheme); err != nil {
			return fmt.Errorf("route %s: %w", route.Path, err)
		}
		seen[route.Path] = true
	}
	return nil
}
