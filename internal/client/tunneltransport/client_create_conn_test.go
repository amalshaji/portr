package tunneltransport

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	clientcfg "github.com/amalshaji/portr/internal/clientconfig"
	"github.com/amalshaji/portr/internal/constants"
	"github.com/go-resty/resty/v2"
)

func TestCreateNewConnection_Success(t *testing.T) {
	newRestyClient = func() *resty.Client {
		return resty.NewWithClient(&http.Client{
			Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/api/v1/connections") {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				body, _ := json.Marshal(map[string]string{"connection_id": "abc123"})
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(string(body))),
				}, nil
			}),
		})
	}
	defer func() { newRestyClient = resty.New }()

	cfg := clientcfg.ClientConfig{
		ServerUrl:    "localhost:8001",
		SecretKey:    "sk",
		UseLocalHost: true,
		Tunnel: clientcfg.Tunnel{
			Type:      constants.Http,
			Subdomain: "test",
		},
	}

	created, err := CreateNewConnection(cfg)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if created.ConnectionID != "abc123" {
		t.Fatalf("expected connection id 'abc123', got '%s'", created.ConnectionID)
	}
}

func TestCreateNewConnection_Error(t *testing.T) {
	newRestyClient = func() *resty.Client {
		return resty.NewWithClient(&http.Client{
			Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				body, _ := json.Marshal(map[string]string{"message": "bad"})
				return &http.Response{
					StatusCode: http.StatusBadRequest,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(string(body))),
				}, nil
			}),
		})
	}
	defer func() { newRestyClient = resty.New }()

	cfg := clientcfg.ClientConfig{
		ServerUrl:    "localhost:8001",
		SecretKey:    "sk",
		UseLocalHost: true,
		Tunnel:       clientcfg.Tunnel{Type: constants.Http, Subdomain: "x"},
	}

	_, err := CreateNewConnection(cfg)
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
}

func TestCreateNewConnection_ReservedSubdomainError(t *testing.T) {
	newRestyClient = func() *resty.Client {
		return resty.NewWithClient(&http.Client{
			Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				body, _ := json.Marshal(map[string]string{
					"code":    "reserved_subdomain",
					"message": "This is a reserved subdomain",
				})
				return &http.Response{
					StatusCode: http.StatusConflict,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(string(body))),
				}, nil
			}),
		})
	}
	defer func() { newRestyClient = resty.New }()

	cfg := clientcfg.ClientConfig{
		ServerUrl:    "localhost:8001",
		SecretKey:    "sk",
		UseLocalHost: true,
		Tunnel:       clientcfg.Tunnel{Type: constants.Http, Subdomain: "reserved"},
	}

	_, err := CreateNewConnection(cfg)
	if !errors.Is(err, ErrReservedSubdomain) {
		t.Fatalf("expected reserved subdomain error, got %v", err)
	}
	if err.Error() != "This is a reserved subdomain" {
		t.Fatalf("expected explicit error message, got %q", err.Error())
	}
}

func TestCreateNewConnection_StubUsesHTTPPayload(t *testing.T) {
	newRestyClient = func() *resty.Client {
		return resty.NewWithClient(&http.Client{
			Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				var payload map[string]any
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Fatalf("decode request body: %v", err)
				}

				if payload["connection_type"] != "http" {
					t.Fatalf("expected stub tunnel to register as http, got %v", payload["connection_type"])
				}
				if payload["subdomain"] != "yaml" {
					t.Fatalf("expected yaml subdomain, got %v", payload["subdomain"])
				}
				if _, ok := payload["response_format"]; ok {
					t.Fatalf("did not expect response_format in server payload")
				}
				if _, ok := payload["response_template"]; ok {
					t.Fatalf("did not expect response_template in server payload")
				}

				body, _ := json.Marshal(map[string]string{"connection_id": "stub123"})
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(string(body))),
				}, nil
			}),
		})
	}
	defer func() { newRestyClient = resty.New }()

	cfg := clientcfg.ClientConfig{
		ServerUrl:    "localhost:8001",
		SecretKey:    "sk",
		UseLocalHost: true,
		Tunnel: clientcfg.Tunnel{
			Type:             constants.Stub,
			Subdomain:        "yaml",
			ResponseFormat:   "application/yml",
			ResponseTemplate: "message: {{message}}",
		},
	}

	created, err := CreateNewConnection(cfg)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if created.ConnectionID != "stub123" {
		t.Fatalf("expected stub connection id, got %q", created.ConnectionID)
	}
}

func TestStubStartErrorUsesSubdomain(t *testing.T) {
	client := New(clientcfg.ClientConfig{
		Tunnel: clientcfg.Tunnel{
			Type:      constants.Stub,
			Subdomain: "portr-stub",
		},
	}, nil, nil, nil)

	err := client.startError(errors.New("boom"))
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "failed to start tunnel 'portr-stub'") {
		t.Fatalf("expected stub subdomain in error, got %v", err)
	}
}

func TestCreateNewConnectionWithContext_Canceled(t *testing.T) {
	newRestyClient = func() *resty.Client {
		return resty.NewWithClient(&http.Client{
			Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				<-r.Context().Done()
				return nil, r.Context().Err()
			}),
		})
	}
	defer func() { newRestyClient = resty.New }()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cfg := clientcfg.ClientConfig{
		ServerUrl:    "localhost:8001",
		SecretKey:    "sk",
		UseLocalHost: true,
		Tunnel:       clientcfg.Tunnel{Type: constants.Http, Subdomain: "x"},
	}

	_, err := CreateNewConnectionWithContext(ctx, cfg)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context canceled error, got %v", err)
	}
}

func TestStartReturnsServerConnectionError(t *testing.T) {
	newRestyClient = func() *resty.Client {
		return resty.NewWithClient(&http.Client{
			Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				body, _ := json.Marshal(map[string]string{"message": "Invalid secret key"})
				return &http.Response{
					StatusCode: http.StatusBadRequest,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(string(body))),
				}, nil
			}),
		})
	}
	defer func() { newRestyClient = resty.New }()

	client := New(clientcfg.ClientConfig{
		ServerUrl:           "localhost:8001",
		SecretKey:           "bad",
		UseLocalHost:        true,
		DisableTerminalLogs: true,
		Tunnel: clientcfg.Tunnel{
			Name:      "demo",
			Type:      constants.Http,
			Host:      "localhost",
			Port:      3000,
			Subdomain: "demo",
		},
	}, nil, nil, nil)

	err := client.Start(context.Background())
	if err == nil {
		t.Fatal("expected startup error, got nil")
	}
	if !strings.Contains(err.Error(), "failed to start tunnel 'demo': server error: Invalid secret key") {
		t.Fatalf("unexpected startup error: %v", err)
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestCreateNewConnection_StaticUsesHTTPPayload(t *testing.T) {
	// The server's connection API only accepts http and tcp, and its ssh
	// handler rejects anything else outright, so this translation must hold.
	newRestyClient = func() *resty.Client {
		return resty.NewWithClient(&http.Client{
			Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				var payload map[string]any
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Fatalf("decode request body: %v", err)
				}

				if payload["connection_type"] != "http" {
					t.Fatalf("expected static tunnel to register as http, got %v", payload["connection_type"])
				}
				if payload["subdomain"] != "site" {
					t.Fatalf("expected site subdomain, got %v", payload["subdomain"])
				}
				if _, ok := payload["dir"]; ok {
					t.Fatalf("did not expect dir in server payload")
				}

				body, _ := json.Marshal(map[string]string{"connection_id": "static123"})
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(string(body))),
				}, nil
			}),
		})
	}
	defer func() { newRestyClient = resty.New }()

	cfg := clientcfg.ClientConfig{
		ServerUrl:    "localhost:8001",
		SecretKey:    "sk",
		UseLocalHost: true,
		Tunnel: clientcfg.Tunnel{
			Type:      constants.Static,
			Subdomain: "site",
			Dir:       "/tmp/dist",
		},
	}

	created, err := CreateNewConnection(cfg)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if created.ConnectionID != "static123" {
		t.Fatalf("expected static connection id, got %q", created.ConnectionID)
	}
}
