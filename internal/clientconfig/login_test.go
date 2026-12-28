package clientconfig

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// loginServer stands in for a Portr server that accepts one code.
type loginServer struct {
	*httptest.Server
	challenge string
}

func newLoginServer(t *testing.T) *loginServer {
	t.Helper()
	s := &loginServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/cli/token", func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Code, Secret string }
		_ = json.NewDecoder(r.Body).Decode(&input)
		w.Header().Set("Content-Type", "application/json")
		sum := sha256.Sum256([]byte(input.Secret))
		if input.Code != "good" || hex.EncodeToString(sum[:]) != s.challenge {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"code":"code_invalid","message":"This login was already used"}`)
			return
		}
		fmt.Fprint(w, `{"secret_key":"portr_new","team_name":"Acme"}`)
	})
	mux.HandleFunc("POST /api/v1/config/download", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "portr_new") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"message":"server_url: new.example.com\nsecret_key: portr_new\n"}`)
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// login runs BrowserLogin and calls back with the given query. "STATE" in it
// stands for the right state.
func (s *loginServer) login(t *testing.T, queries ...string) (team, page string, statuses []int, err error) {
	t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	called := make(chan struct{})
	team, err = BrowserLogin(context.Background(), s.URL, func(address string) {
		opened, parseErr := url.Parse(address)
		if parseErr != nil || opened.Path != "/cli/login" || !strings.HasPrefix(address, s.URL) {
			t.Errorf("unexpected address %q", address)
		}
		values := opened.Query()
		s.challenge = values.Get("challenge")
		if values.Get("name") == "" || strings.Contains(address, "secret") {
			t.Errorf("unexpected address %q", address)
		}
		go func() {
			defer close(called)
			for _, query := range queries {
				query = strings.ReplaceAll(query, "STATE", values.Get("state"))
				resp, err := client.Get("http://127.0.0.1:" + values.Get("port") + "/callback?" + query)
				if err != nil {
					t.Errorf("callback: %v", err)
					return
				}
				resp.Body.Close()
				statuses = append(statuses, resp.StatusCode)
				page = resp.Header.Get("Location")
			}
		}()
	})
	<-called
	return team, page, statuses, err
}

func TestBrowserLoginSavesTheKey(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	useDefaultConfigPath(t, configPath)
	server := newLoginServer(t)

	// A page that guesses the port but not the state changes nothing.
	team, page, statuses, err := server.login(t, "code=good&state=wrong", "code=good", "code=good&state=STATE")
	if err != nil || team != "Acme" {
		t.Fatalf("login: team %q, error %v", team, err)
	}
	if fmt.Sprint(statuses) != "[400 400 303]" || page != server.URL+"/cli/login?result=connected" {
		t.Errorf("unexpected answers %v, page %q", statuses, page)
	}
	saved, err := os.ReadFile(configPath)
	if err != nil || !strings.Contains(string(saved), "portr_new") {
		t.Errorf("config was not saved: %q, %v", saved, err)
	}
}

func TestBrowserLoginStops(t *testing.T) {
	for name, test := range map[string]struct{ query, page, message string }{
		"cancelled": {"error=cancelled&state=STATE", "cancelled", ErrLoginCancelled.Error()},
		"bad code":  {"code=bad&state=STATE", "failed", "This login was already used"},
	} {
		t.Run(name, func(t *testing.T) {
			configPath := filepath.Join(t.TempDir(), "config.yaml")
			useDefaultConfigPath(t, configPath)
			server := newLoginServer(t)
			_, page, _, err := server.login(t, test.query)
			if err == nil || err.Error() != test.message {
				t.Errorf("unexpected error: %v", err)
			}
			if page != server.URL+"/cli/login?result="+test.page {
				t.Errorf("unexpected page %q", page)
			}
			if _, err := os.Stat(configPath); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("expected no config, got %v", err)
			}
		})
	}
}

func TestBrowserLoginEndsWithTheContext(t *testing.T) {
	server := newLoginServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	_, err := BrowserLogin(ctx, server.URL, func(string) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestBrowserLoginNeedsANewEnoughServer(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	_, err := BrowserLogin(context.Background(), server.URL, func(string) { t.Error("the browser opened") })
	if err == nil || !strings.Contains(err.Error(), "portr auth set") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestLoginRemote(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	useDefaultConfigPath(t, configPath)
	if remote := LoginRemote(); remote != HostedServer {
		t.Errorf("without a config: %q", remote)
	}
	if err := os.WriteFile(configPath, []byte("server_url: portr.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if remote := LoginRemote(); remote != "portr.example.com" {
		t.Errorf("with a config: %q", remote)
	}
}
