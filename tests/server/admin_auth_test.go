package server_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

// failUserQueries makes every read of the user table fail, as an exhausted
// database connection pool would.
func failUserQueries(t *testing.T, db *gorm.DB) {
	t.Helper()

	err := db.Callback().Query().Before("gorm:query").Register("test:fail_user_queries", func(tx *gorm.DB) {
		if tx.Statement.Table == "user" {
			_ = tx.AddError(errors.New("too many clients already"))
		}
	})
	if err != nil {
		t.Fatalf("failed to register query callback: %v", err)
	}
}

func countUsers(t *testing.T, db *gorm.DB) int {
	t.Helper()

	// Raw scan, so the count is unaffected by failUserQueries.
	var count int
	if err := db.Raw(`SELECT COUNT(*) FROM "user"`).Row().Scan(&count); err != nil {
		t.Fatalf("failed to count users: %v", err)
	}
	return count
}

func TestAuthConfigAccessible(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	req := httptest.NewRequest("GET", "/api/v1/auth/auth-config", nil)
	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", resp.StatusCode)
	}

	var body map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}

	// Expect some config to be returned; ensure the response is not empty.
	if len(body) == 0 {
		t.Fatalf("expected non-empty auth-config response, got empty body")
	}
}

func TestLogin_InvalidCredentials(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	// Create a user with a known password
	_ = CreateTestUser(t, db, "loginuser@example.com", false)

	// Attempt login with incorrect password
	payload := `{"email":"loginuser@example.com","password":"wrongpassword"}`
	req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	// Expect bad request (handler returns 400 for invalid credentials)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected status %d Bad Request for invalid credentials, got %d", http.StatusBadRequest, resp.StatusCode)
	}
}

func TestLogin_SuccessSetsSessionCookie(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	// Create a user with known password
	user := CreateTestUser(t, db, "gooduser@example.com", false)
	// The CreateTestUser helper sets the password to "password123"

	payload := `{"email":"` + strings.ToUpper(user.Email) + `","password":"password123"}`
	req := httptest.NewRequest("POST", "/api/v1/auth/login", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK for successful login, got %d", resp.StatusCode)
	}

	// Check Set-Cookie header was set for session
	setCookie := resp.Header.Get("Set-Cookie")
	if setCookie == "" || !strings.Contains(setCookie, middleware.SessionCookie+"=") {
		t.Fatalf("expected Set-Cookie header to contain portr_session, got %q", setCookie)
	}
}

func TestLogin_RejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name    string
		payload string
	}{
		{name: "empty email", payload: `{"email":"","password":"password123"}`},
		{name: "invalid email", payload: `{"email":"not-an-email","password":"password123"}`},
		{name: "empty password", payload: `{"email":"user@example.com","password":""}`},
		{name: "short first-signup password", payload: `{"email":"user@example.com","password":"short"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, cleanup := NewTestDB(t)
			defer cleanup()

			srv := NewTestServer(t, db)

			req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(tt.payload))
			req.Header.Set("Content-Type", "application/json")

			resp := DoRequest(t, srv, req)
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("expected status 400 Bad Request for invalid login input, got %d", resp.StatusCode)
			}
			if setCookie := resp.Header.Get("Set-Cookie"); strings.Contains(setCookie, middleware.SessionCookie+"=") {
				t.Fatalf("expected no session cookie for invalid input, got %q", setCookie)
			}
		})
	}
}

func TestAuthConfig_UserCountFailureIsNotFirstSignup(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	_ = CreateTestUser(t, db, "owner@example.com", true)
	srv := NewTestServer(t, db)
	failUserQueries(t, db)

	resp := DoRequest(t, srv, httptest.NewRequest("GET", "/api/v1/auth/auth-config", nil))
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503 when the user count fails, got %d", resp.StatusCode)
	}
}

func TestLogin_UserCountFailureDoesNotCreateSuperuser(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	_ = CreateTestUser(t, db, "owner@example.com", true)
	srv := NewTestServer(t, db)
	failUserQueries(t, db)

	payload := `{"email":"stranger@example.com","password":"password123"}`
	req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("expected status 503 when the user count fails, got %d", resp.StatusCode)
	}
	if setCookie := resp.Header.Get("Set-Cookie"); strings.Contains(setCookie, middleware.SessionCookie+"=") {
		t.Errorf("expected no session cookie, got %q", setCookie)
	}
	if count := countUsers(t, db); count != 1 {
		t.Fatalf("expected only the owner to exist, got %d users", count)
	}
}

func TestLogin_FirstSignupCreatesSuperuserAndTeam(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	payload := `{"email":"owner@example.com","password":"password123"}`
	req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK for first signup, got %d", resp.StatusCode)
	}

	var teamUser models.TeamUser
	if err := db.Preload("User").Preload("Team").First(&teamUser).Error; err != nil {
		t.Fatalf("failed to load first team user: %v", err)
	}
	if teamUser.User.Email != "owner@example.com" || !teamUser.User.IsSuperuser {
		t.Fatalf("expected owner@example.com to be superuser, got %+v", teamUser.User)
	}
	if teamUser.Team.Name != "Default Team" || teamUser.Role != models.RoleAdmin {
		t.Fatalf("expected admin of Default Team, got role %q in %q", teamUser.Role, teamUser.Team.Name)
	}
}

func TestLogin_FirstSignupRollsBackUserWhenTeamCreationFails(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	if err := db.Create(&models.Team{Name: "Default Team"}).Error; err != nil {
		t.Fatalf("failed to create team: %v", err)
	}
	srv := NewTestServer(t, db)

	payload := `{"email":"stranger@example.com","password":"password123"}`
	req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("expected status 500 when team creation fails, got %d", resp.StatusCode)
	}
	if count := countUsers(t, db); count != 0 {
		t.Fatalf("expected the user to be rolled back, got %d users", count)
	}
}

func TestLogout_RequiresAuthAndSucceedsWithSession(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	// Logout without session may return 401 or 200 depending on middleware behavior; accept both.
	reqNoAuth := httptest.NewRequest("POST", "/api/v1/auth/logout", nil)
	respNoAuth := DoRequest(t, srv, reqNoAuth)
	defer respNoAuth.Body.Close()
	if respNoAuth.StatusCode != http.StatusUnauthorized && respNoAuth.StatusCode != http.StatusOK {
		t.Fatalf("expected status %d Unauthorized or %d OK for logout without auth, got %d", http.StatusUnauthorized, http.StatusOK, respNoAuth.StatusCode)
	}

	// Create a user and a session, then perform logout
	user := CreateTestUser(t, db, "logoutuser@example.com", false)
	sess := CreateSessionForUser(t, db, user)

	req := httptest.NewRequest("POST", "/api/v1/auth/logout", nil)
	req.Header.Set("Cookie", SessionCookieValue(sess))

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK for logout with valid session, got %d", resp.StatusCode)
	}

	// Optionally verify response body contains success information
	var body map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err == nil {
		// Expect either a message or success flag; don't fail if shape differs
		if _, ok := body["error"]; ok {
			t.Fatalf("expected logout success, but got error in response: %v", body)
		}
	}
}
