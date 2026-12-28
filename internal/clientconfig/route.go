package clientconfig

import (
	"fmt"
	"net"
	"path"
	"strconv"
	"strings"

	"github.com/amalshaji/portr/internal/constants"
)

// Route sends requests under Path to a different local service than the
// tunnel's own port.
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

// LocalScheme returns the scheme used to reach the route's service. It does not
// inherit the tunnel's scheme.
func (r *Route) LocalScheme() string {
	return localScheme(r.Scheme)
}

// matches reports whether requestPath is the route's path or below it. Only whole
// segments match, so /api does not match /apiary.
func (r *Route) matches(requestPath string) bool {
	rest, ok := strings.CutPrefix(requestPath, r.Path)
	return ok && (rest == "" || rest[0] == '/')
}

// RouteFor returns the most specific route for a request path, or nil when the
// tunnel's own port should serve it. Dot segments are resolved first, so
// /api/../admin cannot reach /admin on the service behind /api.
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
