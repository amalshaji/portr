package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	serverAdmin "github.com/amalshaji/portr/internal/server/admin"
	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"gorm.io/gorm"
)

func newRateLimitServer(t *testing.T, db *gorm.DB) *serverAdmin.Server {
	t.Helper()
	cfg := DefaultAdminConfig()
	cfg.ClientIPHeader = "X-Forwarded-For"
	cfg.ReservedSubdomainLimit = 1000
	return serverAdmin.NewServer(cfg, db)
}

// postFrom sends a request the way the reverse proxy does. An empty address
// stands for a proxy that does not pass the visitor's address on.
func postFrom(t *testing.T, srv *serverAdmin.Server, address, path, payload string) (int, http.Header, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	if address != "" {
		req.Header.Set("X-Forwarded-For", address)
	}
	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, resp.Header, body
}

func loginFrom(t *testing.T, srv *serverAdmin.Server, address, email, password string) (int, http.Header, map[string]any) {
	t.Helper()
	return postFrom(t, srv, address, "/api/v1/auth/login", fmt.Sprintf(`{"email":%q,"password":%q}`, email, password))
}

func TestLogin_RefusesRepeatedFailures(t *testing.T) {
	for _, address := range []string{"203.0.113.1", ""} {
		t.Run("address "+address, func(t *testing.T) {
			db, cleanup := NewTestDB(t)
			defer cleanup()
			CreateTestUser(t, db, "person@example.com", false)
			CreateTestUser(t, db, "colleague@example.com", false)
			srv := newRateLimitServer(t, db)

			for i := range 10 {
				if status, _, _ := loginFrom(t, srv, address, "person@example.com", "wrong"); status != http.StatusBadRequest {
					t.Fatalf("attempt %d: expected 400, got %d", i+1, status)
				}
			}
			status, header, body := loginFrom(t, srv, address, "Person@Example.com", "password123")
			if status != http.StatusTooManyRequests {
				t.Fatalf("expected 429 after repeated failures, got %d", status)
			}
			if wait, err := strconv.Atoi(header.Get("Retry-After")); err != nil || wait < 1 || wait > 60 {
				t.Fatalf("unexpected Retry-After %q", header.Get("Retry-After"))
			}
			if message, _ := body["password"].(string); !strings.HasPrefix(message, "Too many attempts. Try again in ") {
				t.Fatalf("unexpected message: %v", body)
			}

			if status, _, _ := loginFrom(t, srv, address, "colleague@example.com", "password123"); status != http.StatusOK {
				t.Fatalf("expected a colleague to log in, got %d", status)
			}
		})
	}
}

func TestLogin_LimitDoesNotLockOutOtherNetworks(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	CreateTestUser(t, db, "person@example.com", false)
	srv := newRateLimitServer(t, db)

	for range 60 {
		loginFrom(t, srv, "203.0.113.1", "person@example.com", "wrong")
	}
	if status, _, _ := loginFrom(t, srv, "203.0.113.2", "person@example.com", "password123"); status != http.StatusOK {
		t.Fatalf("expected the owner to log in from another network, got %d", status)
	}
}

func TestLogin_LimitsOneNetworkAcrossAccounts(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	CreateTestUser(t, db, "person@example.com", false)
	srv := newRateLimitServer(t, db)

	refused := 0
	for i := range 55 {
		// A forged first address must not help.
		address := fmt.Sprintf("198.51.100.%d, 203.0.113.1", i)
		if status, _, _ := loginFrom(t, srv, address, fmt.Sprintf("guess%d@example.com", i), "wrong"); status == http.StatusTooManyRequests {
			refused++
		}
	}
	if refused < 4 {
		t.Fatalf("expected attempts over the network limit to be refused, got %d refusals", refused)
	}
}

func TestLogin_SuccessfulLoginsAreNotLimited(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	CreateTestUser(t, db, "person@example.com", false)
	srv := newRateLimitServer(t, db)

	for i := range 60 {
		if status, _, _ := loginFrom(t, srv, "203.0.113.1", "person@example.com", "password123"); status != http.StatusOK {
			t.Fatalf("login %d: expected 200, got %d", i+1, status)
		}
	}
}

func TestLogin_SameAnswerForUnknownAccount(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	CreateTestUser(t, db, "person@example.com", false)
	if err := db.Create(&models.User{Email: "github-only@example.com"}).Error; err != nil {
		t.Fatal(err)
	}
	srv := newRateLimitServer(t, db)

	for _, email := range []string{"person@example.com", "github-only@example.com", "nobody@example.com"} {
		status, _, body := loginFrom(t, srv, "203.0.113.1", email, "wrong")
		if status != http.StatusBadRequest || len(body) != 1 || body["password"] != "Email or password is incorrect" {
			t.Fatalf("%s: unexpected answer %d %v", email, status, body)
		}
	}
}

func TestCreateConnection_LimitsPerPersonAndNetwork(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newRateLimitServer(t, db)
	var keys []string
	for i := range 5 {
		user := CreateTestUser(t, db, fmt.Sprintf("tunnels%d@example.com", i), false)
		_, teamUser := CreateTeamAndTeamUser(t, db, fmt.Sprintf("Tunnels %d", i), user, models.RoleMember)
		keys = append(keys, teamUser.SecretKey)
	}
	open := func(address, key string) (int, map[string]any) {
		status, _, body := postFrom(t, srv, address, "/api/v1/connections/", fmt.Sprintf(`{"secret_key":%q,"connection_type":"tcp"}`, key))
		return status, body
	}

	for i := range 100 {
		if status, body := open("203.0.113.1", keys[0]); status != http.StatusOK {
			t.Fatalf("tunnel %d: expected 200, got %d %v", i+1, status, body)
		}
	}
	refused := false
	var body map[string]any
	for range 5 {
		var status int
		if status, body = open("203.0.113.9", keys[0]); status == http.StatusTooManyRequests {
			refused = true
			break
		}
	}
	if !refused || body["code"] != "rate_limited" || body["message"] == "" {
		t.Fatalf("expected a person to be limited on every network, got %v", body)
	}
	if status, _ := open("203.0.113.1", keys[1]); status != http.StatusOK {
		t.Fatalf("expected a colleague to open a tunnel, got %d", status)
	}

	refused = false
	for i := range 400 {
		if status, _ := open("203.0.113.1", "wrong-key-"+strconv.Itoa(i)); status == http.StatusTooManyRequests {
			refused = true
			break
		}
	}
	if !refused {
		t.Fatal("expected one network to be limited")
	}
	if status, _ := open("203.0.113.2", keys[2]); status != http.StatusOK {
		t.Fatalf("expected another network to keep working, got %d", status)
	}
}

func TestReserveSubdomain_LimitsPerPerson(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newRateLimitServer(t, db)
	user := CreateTestUser(t, db, "reserve-fast@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Reserve Fast", user, models.RoleMember)
	session := CreateSessionForUser(t, db, user)

	reserve := func(i int) int {
		resp := reservedSubdomainRequest(t, srv, session, team.Slug, http.MethodPost, "/api/v1/reserved-subdomains/", map[string]string{
			"subdomain": "fast-" + strconv.Itoa(i),
		})
		defer resp.Body.Close()
		return resp.StatusCode
	}
	for i := range 30 {
		if status := reserve(i); status != http.StatusCreated {
			t.Fatalf("reservation %d: expected 201, got %d", i+1, status)
		}
	}
	if status := reserve(30); status != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", status)
	}

	resp := reservedSubdomainRequest(t, srv, session, team.Slug, http.MethodDelete, "/api/v1/reserved-subdomains/fast-0", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected releasing to stay available, got %d", resp.StatusCode)
	}
}

func TestClientIPHeaderSetting(t *testing.T) {
	t.Setenv("PORTR_DB_URL", "sqlite://test.db")
	for _, tt := range []struct{ setting, flyApp, want string }{
		{"", "", "X-Forwarded-For"},
		{"", "my-app", "Fly-Client-IP"},
		{"X-Real-IP", "my-app", "X-Real-IP"},
	} {
		t.Setenv("PORTR_CLIENT_IP_HEADER", tt.setting)
		t.Setenv("FLY_APP_NAME", tt.flyApp)
		if got := serverConfig.Load("").Admin.ClientIPHeader; got != tt.want {
			t.Fatalf("setting %q on Fly app %q: got %q, want %q", tt.setting, tt.flyApp, got, tt.want)
		}
	}
}
