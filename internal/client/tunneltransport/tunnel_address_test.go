package tunneltransport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	clientcfg "github.com/amalshaji/portr/internal/clientconfig"
	"github.com/amalshaji/portr/internal/constants"
	"github.com/go-resty/resty/v2"
)

func TestTunnelAddressComesFromServer(t *testing.T) {
	const saved = "old.example.com"
	tests := map[string]struct {
		response  string
		tunnel    clientcfg.Tunnel
		localhost bool
		want      string
		custom    string
	}{
		"http":                  {response: `{"connection_id":"1","tunnel_url":"https://shop.example.net"}`, tunnel: clientcfg.Tunnel{Type: constants.Http, Subdomain: "shop"}, want: "https://shop.example.net"},
		"custom domain":         {response: `{"connection_id":"1","tunnel_url":"https://shop.example.net","custom_urls":["https://dev.customer.com"]}`, tunnel: clientcfg.Tunnel{Type: constants.Http, Subdomain: "shop"}, want: "https://shop.example.net", custom: "https://dev.customer.com"},
		"tcp":                   {response: `{"connection_id":"1","tunnel_host":"example.net"}`, tunnel: clientcfg.Tunnel{Type: constants.Tcp, RemotePort: 30001}, want: "example.net:30001"},
		"http, older server":    {response: `{"connection_id":"1"}`, tunnel: clientcfg.Tunnel{Type: constants.Http, Subdomain: "shop"}, want: "https://shop.old.example.com"},
		"tcp, older server":     {response: `{"connection_id":"1"}`, tunnel: clientcfg.Tunnel{Type: constants.Tcp, RemotePort: 30001}, want: "old.example.com:30001"},
		"client uses localhost": {response: `{"connection_id":"1","tunnel_url":"https://shop.example.net"}`, tunnel: clientcfg.Tunnel{Type: constants.Http, Subdomain: "shop"}, localhost: true, want: "http://shop.old.example.com"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tt.response))
			}))
			defer server.Close()
			original := newRestyClient
			newRestyClient = func() *resty.Client {
				return resty.NewWithClient(server.Client()).SetBaseURL("").OnBeforeRequest(func(_ *resty.Client, r *resty.Request) error {
					r.URL = strings.Replace(r.URL, "http://", "https://", 1)
					return nil
				})
			}
			defer func() { newRestyClient = original }()

			client := New(clientcfg.ClientConfig{
				ServerUrl: strings.TrimPrefix(server.URL, "https://"), TunnelUrl: saved, Tunnel: tt.tunnel, UseLocalHost: tt.localhost,
			}, nil, nil, nil)
			if id, err := client.createNewConnection(context.Background()); err != nil || id != "1" {
				t.Fatalf("create connection: id %q, error %v", id, err)
			}
			cfg := client.ConfigSnapshot()
			if got := cfg.GetTunnelAddr(); got != tt.want {
				t.Errorf("address = %q, want %q", got, tt.want)
			}
			if got := strings.Join(cfg.CustomURLs, " "); got != tt.custom {
				t.Errorf("custom addresses = %q, want %q", got, tt.custom)
			}
			if cfg.ConnectionID != "" {
				t.Error("the connection would be reused after a reconnect")
			}
		})
	}
}
