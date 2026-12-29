package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
)

func TestDashboardChangesNeedTheDashboard(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	user := CreateTestUser(t, db, "dev@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", user, "admin")
	session := CreateSessionForUser(t, db, user)
	token := middleware.CSRFToken(session.Token)
	const own = "http://localhost:8000"

	for _, test := range []struct {
		name, origin, token, host string
		want                      int
	}{
		{"dashboard", own, token, "", http.StatusOK},
		{"second address of the same server", "https://portr.internal", token, "portr.internal", http.StatusOK},
		{"tunnel address", "http://evil.localhost:8000", token, "", http.StatusForbidden},
		{"address that ends the same", "http://evil-localhost:8000", token, "", http.StatusForbidden},
		{"page without an origin", "null", token, "", http.StatusForbidden},
		{"missing origin", "", token, "", http.StatusForbidden},
		{"missing token", own, "", "", http.StatusForbidden},
		{"token of another session", own, middleware.CSRFToken("other"), "", http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest("PATCH", "/api/v1/user/me/rotate-secret-key", nil)
			req.Header.Set("Cookie", SessionCookieValue(session))
			req.Header.Set("X-Team-Slug", team.Slug)
			if test.origin != "" {
				req.Header.Set("Origin", test.origin)
			}
			if test.token != "" {
				req.Header.Set(middleware.CSRFHeader, test.token)
			}
			if test.host != "" {
				req.Host = test.host
			}
			resp, err := srv.App().Test(req, -1)
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != test.want {
				t.Fatalf("status %d, want %d", resp.StatusCode, test.want)
			}
		})
	}
}

func TestLoginIsRefusedFromAnotherSite(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader("email=dev@example.com&password=password123"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://evil.example.com")
	resp, err := srv.App().Test(req, -1)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || countUsers(t, db) != 0 {
		t.Fatalf("expected the login to be refused, got %d", resp.StatusCode)
	}
}

func TestSignInCookiesBelongToTheDashboardOnly(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServerWithConfig(t, db, func(cfg *serverConfig.AdminConfig) {
		cfg.GithubClientID = "id"
		cfg.GithubSecret = "secret"
	})

	login := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"dev@example.com","password":"password123"}`))
	login.Header.Set("Content-Type", "application/json")
	loginResp := DoRequest(t, srv, login)
	defer loginResp.Body.Close()
	oauthResp := DoRequest(t, srv, httptest.NewRequest("GET", "/api/v1/auth/github", nil))
	defer oauthResp.Body.Close()

	logout := httptest.NewRequest("POST", "/api/v1/auth/logout", nil)
	for _, cookie := range loginResp.Cookies() {
		logout.AddCookie(cookie)
	}
	logoutResp := DoRequest(t, srv, logout)
	defer logoutResp.Body.Close()

	for _, cookie := range logoutResp.Cookies() {
		if cookie.Value != "" || cookie.Expires.IsZero() || cookie.Expires.After(time.Now()) {
			t.Errorf("logout leaves %s in the browser", cookie.Name)
		}
	}

	for name, test := range map[string]struct {
		cookies []*http.Cookie
		count   int
	}{
		"login":  {loginResp.Cookies(), 2},
		"github": {oauthResp.Cookies(), 1},
		"logout": {logoutResp.Cookies(), 2},
	} {
		if len(test.cookies) != test.count {
			t.Errorf("%s: got %d cookies, want %d", name, len(test.cookies), test.count)
		}
		for _, cookie := range test.cookies {
			// Browsers ignore a __Host- cookie that breaks any of these.
			if !strings.HasPrefix(cookie.Name, "__Host-") || !cookie.Secure || cookie.Path != "/" || cookie.Domain != "" {
				t.Errorf("%s: a browser would not lock this cookie to the dashboard: %v", name, cookie)
			}
			if readable := strings.HasSuffix(cookie.Name, "csrf"); cookie.HttpOnly == readable {
				t.Errorf("%s: wrong script access for %s", name, cookie.Name)
			}
		}
	}
}

func TestPagesReplaceAMissingToken(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	session := CreateSessionForUser(t, db, CreateTestUser(t, db, "dev@example.com", false))
	req := httptest.NewRequest("GET", "/acme/overview", nil)
	req.Header.Set("Cookie", SessionCookieValue(session))
	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()
	if cookies := resp.Cookies(); len(cookies) != 1 || cookies[0].Value != middleware.CSRFToken(session.Token) {
		t.Fatalf("expected the token cookie, got %v", cookies)
	}
}

func TestResponsesCarryBrowserProtection(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	for domain, https := range map[string]bool{"localhost:8000": false, "portr.example.com": true} {
		srv := NewTestServerWithConfig(t, db, func(cfg *serverConfig.AdminConfig) {
			cfg.Domain = domain
			cfg.Debug = false
		})
		resp := DoRequest(t, srv, httptest.NewRequest("GET", "/", nil))
		defer resp.Body.Close()
		if resp.Header.Get("X-Frame-Options") != "DENY" || resp.Header.Get("X-Content-Type-Options") != "nosniff" ||
			!strings.Contains(resp.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Errorf("%s: missing headers: %v", domain, resp.Header)
		}
		if got := resp.Header.Get("Strict-Transport-Security") != ""; got != https {
			t.Errorf("%s: HSTS = %v, want %v", domain, got, https)
		}
	}
}
