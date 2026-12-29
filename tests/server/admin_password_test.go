package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	serverAdmin "github.com/amalshaji/portr/internal/server/admin"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

func changePassword(t *testing.T, srv *serverAdmin.Server, session *models.Session, current, password string) (int, map[string]any) {
	t.Helper()
	payload := fmt.Sprintf(`{"current_password":%q,"password":%q}`, current, password)
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/user/me/change-password", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", SessionCookieValue(session))
	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body
}

func isSignedIn(t *testing.T, srv *serverAdmin.Server, session *models.Session) bool {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/user/me/teams", nil)
	req.Header.Set("Cookie", SessionCookieValue(session))
	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func storedUser(t *testing.T, db *gorm.DB, id uint) *models.User {
	t.Helper()
	var user models.User
	if err := db.First(&user, id).Error; err != nil {
		t.Fatal(err)
	}
	return &user
}

func TestChangePassword_NeedsCurrentPassword(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	user := CreateTestUser(t, db, "current@example.com", false)
	session := CreateSessionForUser(t, db, user)
	other := CreateSessionForUser(t, db, user)

	for _, current := range []string{"", "wrong"} {
		status, body := changePassword(t, srv, session, current, "newpassword123")
		if status != http.StatusBadRequest || body["current_password"] != "Current password is incorrect" {
			t.Fatalf("current password %q: unexpected answer %d %v", current, status, body)
		}
	}
	if !storedUser(t, db, user.ID).CheckPassword("password123") {
		t.Fatal("expected the password to stay the same")
	}
	if !isSignedIn(t, srv, other) {
		t.Fatal("expected other sessions to stay signed in after a failed change")
	}
}

func TestChangePassword_SignsOutOtherSessions(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	user := CreateTestUser(t, db, "sessions@example.com", false)
	session := CreateSessionForUser(t, db, user)
	other := CreateSessionForUser(t, db, user)
	colleague := CreateSessionForUser(t, db, CreateTestUser(t, db, "colleague@example.com", false))

	if status, body := changePassword(t, srv, session, "password123", "newpassword123"); status != http.StatusOK {
		t.Fatalf("expected 200, got %d %v", status, body)
	}
	if !isSignedIn(t, srv, session) {
		t.Fatal("expected the session that changed the password to stay signed in")
	}
	if isSignedIn(t, srv, other) {
		t.Fatal("expected the other session to stop working")
	}
	if !isSignedIn(t, srv, colleague) {
		t.Fatal("expected other people to stay signed in")
	}
}

func TestChangePassword_LimitsWrongPasswords(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	session := CreateSessionForUser(t, db, CreateTestUser(t, db, "guess@example.com", false))

	for range 10 {
		changePassword(t, srv, session, "wrong", "newpassword123")
	}
	status, body := changePassword(t, srv, session, "password123", "newpassword123")
	if status != http.StatusTooManyRequests || body["current_password"] == nil {
		t.Fatalf("expected 429, got %d %v", status, body)
	}
}

func TestChangePassword_AddingAPasswordNeedsRecentSignIn(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	user := &models.User{Email: "github-only@example.com"}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	old := CreateSessionForUser(t, db, user)
	if err := db.Model(old).Update("created_at", time.Now().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}

	status, body := changePassword(t, srv, old, "", "newpassword123")
	if status != http.StatusForbidden || body["error"] != "Sign out and in again, then add a password" {
		t.Fatalf("unexpected answer %d %v", status, body)
	}
	if storedUser(t, db, user.ID).Password != nil {
		t.Fatal("expected no password to be added")
	}

	status, body = changePassword(t, srv, CreateSessionForUser(t, db, user), "", "newpassword123")
	if status != http.StatusOK || body["has_password"] != true {
		t.Fatalf("unexpected answer %d %v", status, body)
	}
	if isSignedIn(t, srv, old) {
		t.Fatal("expected the old session to stop working")
	}
}

func TestResetPassword_SignsThePersonOut(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	super := CreateTestUser(t, db, "super@example.com", true)
	_, superTeamUser := CreateTeamAndTeamUser(t, db, "Reset Sessions", super, models.RoleAdmin)
	member := CreateTestUser(t, db, "member@example.com", false)
	memberTeamUser := &models.TeamUser{UserID: member.ID, TeamID: superTeamUser.TeamID, Role: models.RoleMember}
	if err := db.Create(memberTeamUser).Error; err != nil {
		t.Fatal(err)
	}
	superSession := CreateSessionForUser(t, db, super)
	memberSession := CreateSessionForUser(t, db, member)

	reset := func(teamUserID uint) {
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/team/users/%d/reset-password", teamUserID), nil)
		req.Header.Set("Cookie", SessionCookieValue(superSession))
		req.Header.Set("X-Team-Slug", superTeamUser.Team.Slug)
		resp := DoRequest(t, srv, req)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
	}
	reset(memberTeamUser.ID)
	if isSignedIn(t, srv, memberSession) {
		t.Fatal("expected the member's session to stop working")
	}
	reset(superTeamUser.ID)
	if !isSignedIn(t, srv, superSession) {
		t.Fatal("expected the superuser to stay signed in")
	}
}
