package server_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
)

const autoSignupPath = "/api/v1/team/auto-signup"

// openTo lets people at a domain join the team, as if its record was found.
func (i *inviteTest) openTo(domain string) {
	i.t.Helper()
	now := time.Now().UTC()
	if err := i.db.Create(&models.TeamDomain{TeamID: i.team.ID, Domain: domain, Token: "token", FoundAt: &now, CheckedAt: &now}).Error; err != nil {
		i.t.Fatal(err)
	}
	i.call("PATCH", autoSignupPath, `{"enabled":true}`, i.owner, http.StatusOK)
}

func (i *inviteTest) prove(session *models.Session, email string, ago time.Duration) {
	i.db.Model(&models.Session{}).Where("id = ?", session.ID).
		Updates(map[string]any{"proved_email": email, "proved_at": time.Now().UTC().Add(-ago)})
}

func TestTeamAutoSignup_JoinNeedsAProvedAddress(t *testing.T) {
	i := newInviteTest(t)
	i.openTo("example.com")
	joinPath := fmt.Sprintf("/api/v1/user/me/open-teams/%d/join", i.team.ID)
	join := func(session *models.Session, want int, code string) map[string]any {
		t.Helper()
		body := i.call("POST", joinPath, "", session, want)
		if code != "" && body["code"] != code {
			t.Fatalf("join answered %v, want %s", body, code)
		}
		return body
	}

	stranger := CreateSessionForUser(t, i.db, CreateTestUser(t, i.db, "dev@elsewhere.com", false))
	i.prove(stranger, "dev@elsewhere.com", 0)
	join(stranger, http.StatusNotFound, "cannot_join")

	dev := CreateTestUser(t, i.db, "dev@example.com", false)
	session := CreateSessionForUser(t, i.db, dev)
	open := i.call("GET", "/api/v1/user/me/open-teams", "", session, http.StatusOK)
	if teams := open["data"].([]any); len(teams) != 1 || teams[0].(map[string]any)["name"] != "Acme" || open["email_confirmed"] != false {
		t.Fatalf("open teams: %v", open)
	}
	join(session, http.StatusConflict, "email_not_confirmed")
	i.prove(session, "other@example.com", 0)
	join(session, http.StatusConflict, "email_not_confirmed")
	i.prove(session, "dev@example.com", 2*time.Hour)
	join(session, http.StatusConflict, "email_not_confirmed")
	i.prove(session, "dev@example.com", 0)
	if body := join(session, http.StatusOK, ""); body["redirect_to"] != "/acme/overview" {
		t.Fatalf("join: %v", body)
	}
	var member models.TeamUser
	i.db.Where("team_id = ? AND user_id = ?", i.team.ID, dev.ID).First(&member)
	if member.Role != models.RoleMember {
		t.Fatalf("role %q", member.Role)
	}
	if open := i.call("GET", "/api/v1/user/me/open-teams", "", session, http.StatusOK); len(open["data"].([]any)) != 0 {
		t.Fatalf("still offered: %v", open)
	}

	// Leaving is their own choice, so they can come back.
	i.call("DELETE", fmt.Sprintf("/api/v1/team/users/%d", member.ID), "", session, http.StatusOK)
	join(session, http.StatusOK, "")

	// Someone the team removed needs an invite.
	member = models.TeamUser{}
	i.db.Where("team_id = ? AND user_id = ?", i.team.ID, dev.ID).First(&member)
	i.call("DELETE", fmt.Sprintf("/api/v1/team/users/%d", member.ID), "", i.owner, http.StatusOK)
	join(session, http.StatusNotFound, "cannot_join")

	// The same goes for their address on another account.
	i.db.Model(dev).Update("email", "dev@elsewhere.org")
	again := CreateSessionForUser(t, i.db, CreateTestUser(t, i.db, "dev@example.com", false))
	i.prove(again, "dev@example.com", 0)
	join(again, http.StatusNotFound, "cannot_join")
	if open := i.call("GET", "/api/v1/user/me/open-teams", "", again, http.StatusOK); len(open["data"].([]any)) != 0 {
		t.Fatalf("offered to a removed address: %v", open)
	}
	i.db.Model(&models.User{}).Where("email = ?", "dev@example.com").Update("email", "dev@elsewhere.net")
	i.db.Model(dev).Update("email", "dev@example.com")
	_, token := i.invite("dev@example.com", models.RoleMember)
	i.call("POST", "/api/v1/invite/accept", fmt.Sprintf(`{"token":%q}`, token), session, http.StatusOK)

	i.call("PATCH", autoSignupPath, `{"enabled":false}`, i.owner, http.StatusOK)
	late := CreateSessionForUser(t, i.db, CreateTestUser(t, i.db, "late@example.com", false))
	i.prove(late, "late@example.com", 0)
	join(late, http.StatusNotFound, "cannot_join")
}

func TestTeamAutoSignup_Settings(t *testing.T) {
	i := newInviteTest(t)
	i.call("PATCH", autoSignupPath, `{"enabled":true}`, i.owner, http.StatusConflict)
	i.call("PATCH", autoSignupPath, `{}`, i.owner, http.StatusBadRequest)
	added := i.call("POST", autoSignupPath+"/domains", `{"domain":"Example.com"}`, i.owner, http.StatusCreated)
	if added["domain"] != "example.com" || added["verified"] != false || len(added["txt_record"].(string)) < 30 {
		t.Fatalf("added: %v", added)
	}
	i.call("POST", autoSignupPath+"/domains", `{"domain":"gmail.com"}`, i.owner, http.StatusBadRequest)
	domainPath := fmt.Sprintf("%s/domains/%v", autoSignupPath, added["id"])

	// Members and other teams have no say in it.
	member := CreateTestUser(t, i.db, "member@example.com", false)
	if err := i.db.Create(&models.TeamUser{TeamID: i.team.ID, UserID: member.ID, Role: models.RoleMember}).Error; err != nil {
		t.Fatal(err)
	}
	memberSession := CreateSessionForUser(t, i.db, member)
	i.call("GET", autoSignupPath, "", memberSession, http.StatusForbidden)
	i.call("DELETE", domainPath, "", memberSession, http.StatusForbidden)
	rival := CreateTestUser(t, i.db, "rival@example.net", false)
	other, _ := CreateTeamAndTeamUser(t, i.db, "Rival", rival, models.RoleOwner)
	for _, method := range []string{"POST", "DELETE"} {
		path := domainPath
		if method == "POST" {
			path += "/verify"
		}
		if status, _, _ := callJSON(t, i.srv, method, path, "", CreateSessionForUser(t, i.db, rival), other.Slug); status != http.StatusNotFound {
			t.Errorf("another team's %s got %d", method, status)
		}
	}

	i.call("DELETE", domainPath, "", i.owner, http.StatusNoContent)
	if settings := i.call("GET", autoSignupPath, "", i.owner, http.StatusOK); settings["enabled"] != false || len(settings["domains"].([]any)) != 0 {
		t.Fatalf("settings: %v", settings)
	}
}

func TestTeamAutoSignup_IsHostedOnly(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleAdmin)
	session := CreateSessionForUser(t, db, owner)
	for _, path := range []string{autoSignupPath, "/api/v1/user/me/open-teams"} {
		// Unknown addresses show the dashboard page.
		if _, body, _ := callJSON(t, srv, "GET", path, "", session, team.Slug); body != nil {
			t.Errorf("%s answered %v on a self-hosted server", path, body)
		}
	}
}
