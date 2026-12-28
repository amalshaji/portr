package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/amalshaji/portr/internal/server/admin/models"
)

func TestRenameTeam(t *testing.T) {
	for _, hosted := range []bool{false, true} {
		db, cleanup := NewTestDB(t)
		srv := NewTestServer(t, db)
		if hosted {
			srv = newHostedServer(t, db)
		}
		admin := CreateTestUser(t, db, "admin@example.com", false)
		team, _ := CreateTeamAndTeamUser(t, db, "Acme", admin, models.RoleAdmin)
		member := CreateTestUser(t, db, "member@example.com", false)
		other, _ := CreateTeamAndTeamUser(t, db, "Other", member, models.RoleAdmin)
		if err := db.Create(&models.TeamUser{TeamID: team.ID, UserID: member.ID, Role: models.RoleMember}).Error; err != nil {
			t.Fatal(err)
		}
		adminSession, memberSession := CreateSessionForUser(t, db, admin), CreateSessionForUser(t, db, member)

		// Only hosted teams can share a name.
		sameName := http.StatusBadRequest
		if hosted {
			sameName = http.StatusOK
		}
		for _, step := range []struct {
			body    string
			session *models.Session
			slug    string
			status  int
			name    string
		}{
			{`{"name":" New name "}`, adminSession, team.Slug, http.StatusOK, "New name"},
			{`{"name":"New name"}`, adminSession, team.Slug, http.StatusOK, "New name"},
			{`{"name":"  "}`, adminSession, team.Slug, http.StatusBadRequest, "New name"},
			{`{"name":"` + strings.Repeat("a", 65) + `"}`, adminSession, team.Slug, http.StatusBadRequest, "New name"},
			{`{"name":"Mine"}`, memberSession, team.Slug, http.StatusForbidden, "New name"},
			{`{"name":"Mine"}`, nil, team.Slug, http.StatusUnauthorized, "New name"},
			{`{"name":"New name"}`, memberSession, other.Slug, sameName, "New name"},
		} {
			status, body, _ := callJSON(t, srv, "PATCH", "/api/v1/team/", step.body, step.session, step.slug)
			if status != step.status {
				t.Errorf("hosted = %v, %s: %d %v, want %d", hosted, step.body, status, body, step.status)
			}
			var after models.Team
			db.First(&after, team.ID)
			if after.Name != step.name || after.Slug != "acme" {
				t.Errorf("hosted = %v, %s: team is %q at %q", hosted, step.body, after.Name, after.Slug)
			}
		}

		// The old address still opens the team.
		if status, _, _ := callJSON(t, srv, "GET", "/api/v1/team/users", "", adminSession, "acme"); status != http.StatusOK {
			t.Errorf("hosted = %v: the old address answered %d", hosted, status)
		}
		cleanup()
	}
}
