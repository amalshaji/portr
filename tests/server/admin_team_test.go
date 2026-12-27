package server_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	serverAdmin "github.com/amalshaji/portr/internal/server/admin"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

type teamResponse struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type addUserResponse struct {
	TeamUser struct {
		ID   uint `json:"id"`
		User struct {
			ID          uint    `json:"id"`
			Email       string  `json:"email"`
			FirstName   *string `json:"first_name"`
			LastName    *string `json:"last_name"`
			IsSuperuser bool    `json:"is_superuser"`
		} `json:"user"`
		Role      string `json:"role"`
		SecretKey string `json:"secret_key"`
		CreatedAt string `json:"created_at"`
	} `json:"team_user"`
	Password *string `json:"password,omitempty"`
}

func TestCreateTeam_SuperuserSucceeds(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	admin := CreateTestUser(t, db, "admin-team@example.com", true)
	adminSess := CreateSessionForUser(t, db, admin)

	payload := `{"name":"Test Team"}`
	req := httptest.NewRequest("POST", "/api/v1/team/", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", SessionCookieValue(adminSess))

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", resp.StatusCode)
	}

	var tr teamResponse
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if tr.Name != "Test Team" {
		t.Fatalf("expected team name 'Test Team', got %q", tr.Name)
	}
	if tr.Slug == "" {
		t.Fatalf("expected non-empty slug in response")
	}

	// Verify team exists in DB
	var team models.Team
	if err := db.Where("slug = ?", tr.Slug).First(&team).Error; err != nil {
		t.Fatalf("expected team to be persisted in DB: %v", err)
	}
}

func TestCreateTeam_NoTrailingSlashSucceeds(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	admin := CreateTestUser(t, db, "admin-team-no-slash@example.com", true)
	adminSess := CreateSessionForUser(t, db, admin)

	payload := `{"name":"No Slash Team"}`
	req := httptest.NewRequest("POST", "/api/v1/team", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", SessionCookieValue(adminSess))

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", resp.StatusCode)
	}

	var tr teamResponse
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if tr.Name != "No Slash Team" {
		t.Fatalf("expected team name 'No Slash Team', got %q", tr.Name)
	}
	if tr.Slug != "no-slash-team" {
		t.Fatalf("expected slug 'no-slash-team', got %q", tr.Slug)
	}
}

func TestListTeams_NoTrailingSlashSucceeds(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	admin := CreateTestUser(t, db, "admin-list-team-no-slash@example.com", true)
	team, _ := CreateTeamAndTeamUser(t, db, "No Slash List Team", admin, models.RoleAdmin)
	adminSess := CreateSessionForUser(t, db, admin)

	req := httptest.NewRequest("GET", "/api/v1/team", nil)
	req.Header.Set("Cookie", SessionCookieValue(adminSess))

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", resp.StatusCode)
	}

	var teams []teamResponse
	if err := json.NewDecoder(resp.Body).Decode(&teams); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(teams) != 1 || teams[0].Slug != team.Slug {
		t.Fatalf("expected team list to include %q, got %v", team.Slug, teams)
	}
}

func TestCreateTeam_NonSuperuserBlocked(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	user := CreateTestUser(t, db, "user-team@example.com", false)
	userSess := CreateSessionForUser(t, db, user)

	payload := `{"name":"Forbidden Team"}`
	req := httptest.NewRequest("POST", "/api/v1/team/", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", SessionCookieValue(userSess))

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected status %d Forbidden for non-superuser, got %d", http.StatusForbidden, resp.StatusCode)
	}
}

func TestAddUser_AsAdminSucceeds(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	// Create an existing user who will be the team admin (not superuser)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	_, ownerTeamUser := CreateTeamAndTeamUser(t, db, "Owner Team", owner, "admin")

	// Create session for owner
	ownerSess := CreateSessionForUser(t, db, owner)

	// Add a new user to the team via API
	reqBody := map[string]interface{}{
		"email": "NewUser@Example.com",
		"role":  "member",
	}
	bodyBytes, _ := json.Marshal(reqBody)

	req := httptest.NewRequest("POST", "/api/v1/team/add", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", SessionCookieValue(ownerSess))
	req.Header.Set("X-Team-Slug", ownerTeamUser.Team.Slug)

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK adding user as admin, got %d", resp.StatusCode)
	}

	var ar addUserResponse
	if err := json.NewDecoder(resp.Body).Decode(&ar); err != nil {
		t.Fatalf("failed to decode add user response: %v", err)
	}

	if ar.TeamUser.User.Email != "newuser@example.com" {
		t.Fatalf("expected returned user email to be newuser@example.com, got %q", ar.TeamUser.User.Email)
	}
	if ar.TeamUser.SecretKey != "" {
		t.Fatal("expected invite response not to expose the new user's secret key")
	}

	// Verify the user exists in DB
	var user models.User
	if err := db.Where("email = ?", "newuser@example.com").First(&user).Error; err != nil {
		t.Fatalf("expected new user to be created in DB: %v", err)
	}

	// Verify team_user linkage exists
	var teamUser models.TeamUser
	if err := db.Where("user_id = ? AND team_id = ?", user.ID, ownerTeamUser.Team.ID).First(&teamUser).Error; err != nil {
		t.Fatalf("expected team_user to be created linking new user to team: %v", err)
	}
}

func TestAddUser_OmitsPasswordWhenAutoSignupEnabled(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)
	owner := CreateTestUser(t, db, "owner-auto-signup@example.com", false)
	_, ownerTeamUser := CreateTeamAndTeamUser(t, db, "Auto Signup Team", owner, models.RoleAdmin)
	ownerSess := CreateSessionForUser(t, db, owner)
	settings := models.DefaultAutoSignupSettings()
	settings.ID = 1
	settings.AutoSignupEnabled = true
	if err := db.Create(&settings).Error; err != nil {
		t.Fatalf("create auto signup settings: %v", err)
	}

	req := httptest.NewRequest("POST", "/api/v1/team/add", strings.NewReader(`{"email":"github-invite@example.com","role":"member"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", SessionCookieValue(ownerSess))
	req.Header.Set("X-Team-Slug", ownerTeamUser.Team.Slug)

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	var result addUserResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if result.Password != nil {
		t.Fatalf("expected no password, got %q", *result.Password)
	}
}

func TestAddUser_DoesNotResetExistingUserPassword(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)
	owner := CreateTestUser(t, db, "owner-existing@example.com", false)
	_, ownerTeamUser := CreateTeamAndTeamUser(t, db, "Existing User Team", owner, models.RoleAdmin)
	ownerSess := CreateSessionForUser(t, db, owner)
	existing := CreateTestUser(t, db, "existing-invite@example.com", false)
	originalHash := *existing.Password

	req := httptest.NewRequest("POST", "/api/v1/team/add", strings.NewReader(`{"email":"existing-invite@example.com","role":"member"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", SessionCookieValue(ownerSess))
	req.Header.Set("X-Team-Slug", ownerTeamUser.Team.Slug)

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	var result addUserResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if result.Password != nil {
		t.Fatal("expected no password for existing user")
	}
	if err := db.First(existing, existing.ID).Error; err != nil {
		t.Fatalf("reload existing user: %v", err)
	}
	if existing.Password == nil || *existing.Password != originalHash {
		t.Fatal("expected existing password hash to remain unchanged")
	}
}

func TestAddUser_NonAdminForbidden(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	// Create an existing user who will be a member (not admin)
	member := CreateTestUser(t, db, "member@example.com", false)
	_, memberTeamUser := CreateTeamAndTeamUser(t, db, "Member Team", member, "member")

	memberSess := CreateSessionForUser(t, db, member)

	reqBody := map[string]interface{}{
		"email": "another@example.com",
		"role":  "member",
	}
	bodyBytes, _ := json.Marshal(reqBody)

	req := httptest.NewRequest("POST", "/api/v1/team/add", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", SessionCookieValue(memberSess))
	req.Header.Set("X-Team-Slug", memberTeamUser.Team.Slug)

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected status %d Forbidden for non-admin, got %d", http.StatusForbidden, resp.StatusCode)
	}
}

func removeTeamUser(t *testing.T, srv *serverAdmin.Server, session *models.Session, teamUser *models.TeamUser) int {
	t.Helper()

	req := httptest.NewRequest("DELETE", fmt.Sprintf("/api/v1/team/users/%d", teamUser.ID), nil)
	req.Header.Set("Cookie", SessionCookieValue(session))
	req.Header.Set("X-Team-Slug", teamUser.Team.Slug)

	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestRemoveUser_LastSuperuserCannotBeDeleted(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	owner := CreateTestUser(t, db, "owner@example.com", true)
	_, ownerTeamUser := CreateTeamAndTeamUser(t, db, "Default Team", owner, models.RoleAdmin)
	// Another user must not count as a remaining superuser.
	_ = CreateTestUser(t, db, "member@example.com", false)
	srv := NewTestServer(t, db)

	if status := removeTeamUser(t, srv, CreateSessionForUser(t, db, owner), ownerTeamUser); status != http.StatusBadRequest {
		t.Errorf("expected status 400 when removing the last superuser, got %d", status)
	}
	if err := db.First(&models.User{}, owner.ID).Error; err != nil {
		t.Errorf("expected the last superuser to remain: %v", err)
	}
	if err := db.First(&models.TeamUser{}, ownerTeamUser.ID).Error; err != nil {
		t.Errorf("expected the team membership to be rolled back: %v", err)
	}
}

func TestRemoveUser_SuperuserCanBeDeletedWhenAnotherRemains(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	owner := CreateTestUser(t, db, "owner@example.com", true)
	_, ownerTeamUser := CreateTeamAndTeamUser(t, db, "Default Team", owner, models.RoleAdmin)
	_ = CreateTestUser(t, db, "second@example.com", true)
	srv := NewTestServer(t, db)

	if status := removeTeamUser(t, srv, CreateSessionForUser(t, db, owner), ownerTeamUser); status != http.StatusOK {
		t.Fatalf("expected status 200 when another superuser remains, got %d", status)
	}
	if err := db.First(&models.User{}, owner.ID).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected the user to be deleted, got error %v", err)
	}
}

func TestRemoveUser_LastSuperuserCanLeaveOneOfSeveralTeams(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	owner := CreateTestUser(t, db, "owner@example.com", true)
	_, ownerTeamUser := CreateTeamAndTeamUser(t, db, "Default Team", owner, models.RoleAdmin)
	_, _ = CreateTeamAndTeamUser(t, db, "Second Team", owner, models.RoleAdmin)
	srv := NewTestServer(t, db)

	if status := removeTeamUser(t, srv, CreateSessionForUser(t, db, owner), ownerTeamUser); status != http.StatusOK {
		t.Fatalf("expected status 200 when another membership remains, got %d", status)
	}
	if err := db.First(&models.User{}, owner.ID).Error; err != nil {
		t.Fatalf("expected the superuser to remain: %v", err)
	}
}
