package config

import "testing"

func load(t *testing.T, env map[string]string) *Config {
	t.Helper()
	t.Setenv("PORTR_DB_URL", "sqlite://:memory:")
	for _, name := range []string{"PORTR_DOMAIN", "PORTR_TUNNEL_DOMAIN", "PORTR_TUNNEL_USE_LOCALHOST", "PORTR_PROXY_PORT", "PORTR_TRANSPORT"} {
		t.Setenv(name, env[name])
	}
	return Load("")
}

func TestTunnelAddresses(t *testing.T) {
	tests := map[string]struct {
		env              map[string]string
		httpURL, tcpHost string
		tunnelHost       string
		notTunnels       []string
		dashboardRefuses map[string]bool
	}{
		"one domain": {
			env:              map[string]string{"PORTR_DOMAIN": "example.com"},
			httpURL:          "https://shop.example.com",
			tcpHost:          "example.com",
			tunnelHost:       "Shop.Example.com",
			notTunnels:       []string{"example.com", "shop.example.net", "shop"},
			dashboardRefuses: map[string]bool{"example.com": false, "shop.example.com": false, "localhost:8000": false},
		},
		"two domains": {
			env:              map[string]string{"PORTR_DOMAIN": "app.example.com", "PORTR_TUNNEL_DOMAIN": "https://Example.net/"},
			httpURL:          "https://shop.example.net",
			tcpHost:          "example.net",
			tunnelHost:       "shop.example.net",
			notTunnels:       []string{"app.example.com", "shop.app.example.com", "example.net", "notexample.net"},
			dashboardRefuses: map[string]bool{"app.example.com": false, "shop.example.net": true, "example.net": true, "localhost:8000": false, "10.0.0.5": false},
		},
		"dashboard under the tunnel domain": {
			env:              map[string]string{"PORTR_DOMAIN": "app.example.com", "PORTR_TUNNEL_DOMAIN": "example.com"},
			httpURL:          "https://shop.example.com",
			tcpHost:          "example.com",
			tunnelHost:       "shop.example.com",
			notTunnels:       []string{"app.example.com"},
			dashboardRefuses: map[string]bool{"app.example.com": false, "shop.example.com": true},
		},
		"local development": {
			env:              map[string]string{"PORTR_DOMAIN": "localhost:8000", "PORTR_TUNNEL_USE_LOCALHOST": "true"},
			httpURL:          "http://shop.localhost:8001",
			tcpHost:          "localhost",
			tunnelHost:       "shop.localhost:8001",
			notTunnels:       []string{"localhost:8001"},
			dashboardRefuses: map[string]bool{"localhost:8000": false},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cfg := load(t, tt.env)
			if got := cfg.Admin.HTTPTunnelURL("shop"); got != tt.httpURL {
				t.Errorf("http address = %q, want %q", got, tt.httpURL)
			}
			if got := cfg.Admin.TCPTunnelHost(); got != tt.tcpHost {
				t.Errorf("tcp host = %q, want %q", got, tt.tcpHost)
			}
			if subdomain, ok := cfg.TunnelSubdomain(tt.tunnelHost); !ok || subdomain != "shop" {
				t.Errorf("TunnelSubdomain(%q) = %q, %v", tt.tunnelHost, subdomain, ok)
			}
			for _, host := range tt.notTunnels {
				if subdomain, ok := cfg.TunnelSubdomain(host); ok {
					t.Errorf("%q was taken for tunnel %q", host, subdomain)
				}
			}
			for host, refuses := range tt.dashboardRefuses {
				if got := cfg.Admin.ServesOnlyTunnels(host); got != refuses {
					t.Errorf("dashboard refuses %q = %v, want %v", host, got, refuses)
				}
			}
		})
	}
}
