package server_test

import (
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

func roleOf(t *testing.T, db *gorm.DB, id uint) string {
	t.Helper()
	var roles []string
	if err := db.Model(&models.TeamUser{}).Where("id = ?", id).Pluck("role", &roles).Error; err != nil {
		t.Fatalf("load role: %v", err)
	}
	if len(roles) == 0 {
		return ""
	}
	return roles[0]
}

func rolePath(member *models.TeamUser) string {
	return fmt.Sprintf("/api/v1/team/users/%d", member.ID)
}

func TestChangeRole_HostedRules(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newHostedServer(t, db)
	ownerUser := CreateTestUser(t, db, "owner@example.com", false)
	team, owner := CreateTeamAndTeamUser(t, db, "Acme", ownerUser, models.RoleOwner)
	join := func(email, role string, superuser bool) (*models.TeamUser, *models.Session) {
		user := CreateTestUser(t, db, email, superuser)
		return createTeamMembership(t, db, user, team, role), CreateSessionForUser(t, db, user)
	}
	ownerSession := CreateSessionForUser(t, db, ownerUser)
	admin, adminSession := join("admin@example.com", models.RoleAdmin, false)
	member, memberSession := join("member@example.com", models.RoleMember, false)
	staff, staffSession := join("staff@example.com", models.RoleMember, true)
	_, outsider := CreateTeamAndTeamUser(t, db, "Other", CreateTestUser(t, db, "other@example.com", false), models.RoleOwner)

	steps := []struct {
		name    string
		session *models.Session
		target  *models.TeamUser
		role    string
		want    int
	}{
		{"signed out", nil, member, models.RoleAdmin, http.StatusUnauthorized},
		{"member promotes themselves", memberSession, member, models.RoleAdmin, http.StatusForbidden},
		{"admin demotes the owner", adminSession, owner, models.RoleMember, http.StatusForbidden},
		{"staff demotes the owner", staffSession, owner, models.RoleMember, http.StatusForbidden},
		{"owner steps down", ownerSession, owner, models.RoleMember, http.StatusForbidden},
		{"admin makes themselves owner", adminSession, admin, models.RoleOwner, http.StatusBadRequest},
		{"owner makes a second owner", ownerSession, admin, models.RoleOwner, http.StatusBadRequest},
		{"unknown role", ownerSession, member, "root", http.StatusBadRequest},
		{"empty role", ownerSession, member, "", http.StatusBadRequest},
		{"admin changes their own role", adminSession, admin, models.RoleMember, http.StatusForbidden},
		{"admin changes a superuser", adminSession, staff, models.RoleAdmin, http.StatusForbidden},
		{"someone in another team", ownerSession, outsider, models.RoleMember, http.StatusNotFound},
		{"admin promotes a member", adminSession, member, models.RoleAdmin, http.StatusOK},
		{"the new admin demotes the first", memberSession, admin, models.RoleMember, http.StatusOK},
		{"who can no longer manage", adminSession, member, models.RoleMember, http.StatusForbidden},
		{"owner demotes an admin", ownerSession, member, models.RoleMember, http.StatusOK},
	}
	for _, step := range steps {
		before := roleOf(t, db, step.target.ID)
		status, body, _ := callJSON(t, srv, "PATCH", rolePath(step.target), fmt.Sprintf(`{"role":%q}`, step.role), step.session, team.Slug)
		if status != step.want {
			t.Fatalf("%s: status %d, want %d, body %v", step.name, status, step.want, body)
		}
		want := before
		if status == http.StatusOK {
			want = step.role
			if body["role"] != step.role {
				t.Errorf("%s: response has role %v", step.name, body["role"])
			}
		}
		if got := roleOf(t, db, step.target.ID); got != want {
			t.Errorf("%s: role is %q, want %q", step.name, got, want)
		}
	}
}

func TestChangeRole_SelfHosted(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	admin := CreateTestUser(t, db, "admin@example.com", true)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", admin, models.RoleAdmin)
	member := createTeamMembership(t, db, CreateTestUser(t, db, "member@example.com", false), team, models.RoleMember)
	session := CreateSessionForUser(t, db, admin)

	if status, _, _ := callJSON(t, srv, "PATCH", rolePath(member), `{"role":"owner"}`, session, team.Slug); status != http.StatusBadRequest {
		t.Errorf("expected owner to be refused, got %d", status)
	}
	if status, _, _ := callJSON(t, srv, "PATCH", rolePath(member), `{"role":"admin"}`, session, team.Slug); status != http.StatusOK {
		t.Errorf("expected admin to be given, got %d", status)
	}
}

func TestLeaveTeam_Hosted(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newHostedServer(t, db)
	ownerUser := CreateTestUser(t, db, "owner@example.com", false)
	team, owner := CreateTeamAndTeamUser(t, db, "Acme", ownerUser, models.RoleOwner)

	for _, role := range []string{models.RoleMember, models.RoleAdmin} {
		user := CreateTestUser(t, db, role+"@example.com", false)
		leaver := createTeamMembership(t, db, user, team, role)
		leaver.Team = *team
		session := CreateSessionForUser(t, db, user)

		if status := removeTeamUser(t, srv, session, owner); status != http.StatusForbidden {
			t.Errorf("expected a %s not to remove the owner, got %d", role, status)
		}
		if status := removeTeamUser(t, srv, session, leaver); status != http.StatusOK {
			t.Errorf("expected a %s to leave, got %d", role, status)
		}
		if got := roleOf(t, db, leaver.ID); got != "" {
			t.Errorf("still in the team as %q", got)
		}
		if status, _, _ := callJSON(t, srv, "GET", "/api/v1/team/users", "", session, team.Slug); status != http.StatusForbidden {
			t.Errorf("expected the team to be closed to them, got %d", status)
		}
		if err := db.First(&models.User{}, user.ID).Error; err != nil {
			t.Errorf("expected the account to stay: %v", err)
		}
	}

	if status := removeTeamUser(t, srv, CreateSessionForUser(t, db, ownerUser), owner); status != http.StatusBadRequest {
		t.Errorf("expected the owner to stay, got %d", status)
	}
}

func TestLeaveTeam_MembersCannotRemoveOthers(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newHostedServer(t, db)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", CreateTestUser(t, db, "owner@example.com", false), models.RoleOwner)
	user := CreateTestUser(t, db, "member@example.com", false)
	createTeamMembership(t, db, user, team, models.RoleMember)
	other := createTeamMembership(t, db, CreateTestUser(t, db, "other@example.com", false), team, models.RoleMember)
	other.Team = *team

	if status := removeTeamUser(t, srv, CreateSessionForUser(t, db, user), other); status != http.StatusForbidden {
		t.Errorf("expected a refusal, got %d", status)
	}
}

func TestLeaveTeam_SelfHostedMembersAskAnAdmin(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", CreateTestUser(t, db, "admin@example.com", true), models.RoleAdmin)
	user := CreateTestUser(t, db, "member@example.com", false)
	member := createTeamMembership(t, db, user, team, models.RoleMember)
	member.Team = *team

	if status := removeTeamUser(t, srv, CreateSessionForUser(t, db, user), member); status != http.StatusForbidden {
		t.Errorf("expected a refusal, got %d", status)
	}
	if err := db.First(&models.User{}, user.ID).Error; err != nil {
		t.Errorf("expected the account to stay: %v", err)
	}
}

func TestChangeRole_AdminsDemotingEachOther(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newHostedServer(t, db)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", CreateTestUser(t, db, "owner@example.com", false), models.RoleOwner)
	var admins [2]*models.TeamUser
	var sessions [2]*models.Session
	for i := range admins {
		user := CreateTestUser(t, db, fmt.Sprintf("admin%d@example.com", i), false)
		admins[i] = createTeamMembership(t, db, user, team, models.RoleAdmin)
		sessions[i] = CreateSessionForUser(t, db, user)
	}

	var statuses [2]int
	var wg sync.WaitGroup
	for i := range admins {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i], _, _ = callJSON(t, srv, "PATCH", rolePath(admins[1-i]), `{"role":"member"}`, sessions[i], team.Slug)
		}()
	}
	wg.Wait()

	// The first one through wins, and the other is no longer an admin.
	if statuses[0] == http.StatusOK && statuses[1] == http.StatusOK {
		t.Error("both changes went through")
	}
}
