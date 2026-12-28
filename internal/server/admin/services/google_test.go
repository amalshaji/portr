package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"golang.org/x/oauth2"
)

func idToken(t *testing.T, changes map[string]any) string {
	t.Helper()
	claims := map[string]any{
		"iss": "https://accounts.google.com", "aud": "client", "exp": time.Now().Add(time.Hour).Unix(),
		"nonce": "nonce", "sub": "1234567890", "email": "Dev@Gmail.com", "email_verified": true, "name": "Dev",
	}
	maps.Copy(claims, changes)
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	return "header." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"
}

func TestGoogleAccount_KnowsWhoRunsTheMailbox(t *testing.T) {
	tests := []struct {
		name    string
		changes map[string]any
		email   string
		runs    bool
	}{
		{"gmail", nil, "dev@gmail.com", true},
		{"workspace", map[string]any{"email": "dev@example.com", "hd": "example.com"}, "dev@example.com", true},
		{"other address", map[string]any{"email": "dev@example.com"}, "dev@example.com", false},
		{"looks like gmail", map[string]any{"email": "dev@notgmail.com"}, "dev@notgmail.com", false},
		{"verified as text", map[string]any{"email_verified": "true"}, "dev@gmail.com", true},
		{"unverified", map[string]any{"email_verified": false, "hd": "example.com"}, "", false},
		{"unverified as text", map[string]any{"email_verified": "false"}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			account, err := googleAccount(idToken(t, tt.changes), "client", "nonce", time.Now())
			if err != nil {
				t.Fatal(err)
			}
			if account.ID != "1234567890" || account.Email != tt.email || account.RunsMailbox != tt.runs {
				t.Fatalf("got %+v", account)
			}
		})
	}
}

func TestGoogleAccount_RefusesOtherTokens(t *testing.T) {
	for name, changes := range map[string]map[string]any{
		"issuer":   {"iss": "https://example.com"},
		"audience": {"aud": "another-client"},
		"expired":  {"exp": time.Now().Add(-time.Second).Unix()},
		"nonce":    {"nonce": "another"},
		"no nonce": {"nonce": ""},
		"subject":  {"sub": ""},
	} {
		if _, err := googleAccount(idToken(t, changes), "client", "nonce", time.Now()); err == nil {
			t.Errorf("%s: token was accepted", name)
		}
	}
	for _, token := range []string{"", "a.b", "a.!.c", "a.e30.c"} {
		if _, err := googleAccount(token, "client", "", time.Now()); err == nil {
			t.Errorf("%q was accepted", token)
		}
	}
}

func TestGoogleService_SendsWhatTheCallbackChecks(t *testing.T) {
	service := NewGoogleService(&serverConfig.AdminConfig{Domain: "app.example.com", GoogleClientID: "client", GoogleSecret: "secret"})
	verifier := oauth2.GenerateVerifier()
	address, err := url.Parse(service.AuthURL("state", verifier, "nonce"))
	if err != nil {
		t.Fatal(err)
	}
	query := address.Query()
	if query.Get("state") != "state" || query.Get("nonce") != "nonce" || query.Get("code_challenge_method") != "S256" ||
		query.Get("scope") != "openid email profile" || query.Get("redirect_uri") != "https://app.example.com/api/v1/auth/google/callback" {
		t.Fatalf("unexpected address %s", address)
	}

	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		form, _ := url.ParseQuery(string(body))
		if form.Get("code") != "code" || form.Get("code_verifier") != verifier || form.Get("client_secret") != "secret" {
			t.Errorf("unexpected exchange %v", form)
		}
		answer, _ := json.Marshal(map[string]any{"access_token": "token", "token_type": "Bearer", "id_token": idToken(t, nil)})
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(string(answer))),
		}, nil
	})}
	account, err := service.Account(context.WithValue(context.Background(), oauth2.HTTPClient, client), "code", verifier, "nonce")
	if err != nil || account.Email != "dev@gmail.com" {
		t.Fatalf("got %+v, %v", account, err)
	}
}
