package server_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	serverdb "github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/server/service"
	"github.com/amalshaji/portr/internal/server/teamrules"
)

func TestWhoCanOpenTCPTunnels(t *testing.T) {
	for _, hosted := range []bool{false, true} {
		t.Run(fmt.Sprintf("hosted=%v", hosted), func(t *testing.T) {
			db, cleanup := NewTestDB(t)
			defer cleanup()
			srv := NewTestServerWithConfig(t, db, func(cfg *serverConfig.AdminConfig) { cfg.Hosted = hosted })
			tunnels := service.New(&serverdb.Db{Conn: db})
			tunnels.Hosted = hosted

			owner := CreateTestUser(t, db, "owner@example.com", false)
			team, ownerMember := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
			givePlan(t, db, team, models.PlanTeam)
			join := func(email, role string, superuser bool) (*models.User, *models.TeamUser) {
				user := CreateTestUser(t, db, email, superuser)
				member := &models.TeamUser{TeamID: team.ID, UserID: user.ID, Role: role}
				if err := db.Create(member).Error; err != nil {
					t.Fatal(err)
				}
				return user, member
			}
			_, admin := join("admin@example.com", models.RoleAdmin, false)
			memberUser, member := join("member@example.com", models.RoleMember, false)
			_, staff := join("staff@example.com", models.RoleMember, true)
			ownerSession, memberSession := CreateSessionForUser(t, db, owner), CreateSessionForUser(t, db, memberUser)

			request := func(who *models.TeamUser, kind string) (int, map[string]any) {
				status, body, _ := callJSON(t, srv, "POST", "/api/v1/connections/", fmt.Sprintf(`{"secret_key":%q,"connection_type":%q,"subdomain":"shop"}`, who.SecretKey, kind), nil, "")
				return status, body
			}
			const path = "/api/v1/team/tunnel-access"
			if _, body, _ := callJSON(t, srv, "GET", path, "", memberSession, team.Slug); body["tcp_access"] != "everyone" {
				t.Fatalf("new team: %v", body)
			}
			status, requested := request(member, "tcp")
			if status != http.StatusOK {
				t.Fatalf("a member was refused before the change: %d %v", status, requested)
			}

			if status, _, _ := callJSON(t, srv, "PATCH", path, `{"tcp_access":"admins"}`, memberSession, team.Slug); status != http.StatusForbidden {
				t.Fatalf("a member changed the setting: %d", status)
			}
			for _, input := range []string{`{}`, `{"tcp_access":"nobody"}`} {
				if status, _, _ := callJSON(t, srv, "PATCH", path, input, ownerSession, team.Slug); status != http.StatusBadRequest {
					t.Fatalf("%s: %d", input, status)
				}
			}
			if status, body, _ := callJSON(t, srv, "PATCH", path, `{"tcp_access":"admins"}`, ownerSession, team.Slug); status != http.StatusOK || body["tcp_access"] != "admins" {
				t.Fatalf("an owner could not change the setting: %d %v", status, body)
			}

			if status, body := request(member, "tcp"); status != http.StatusForbidden || body["code"] != "tcp_admins_only" || body["message"] != teamrules.ErrTCPAdminsOnly.Message {
				t.Errorf("member: %d %v", status, body)
			}
			if status, body := request(member, "http"); status != http.StatusOK {
				t.Errorf("a member's http tunnel: %d %v", status, body)
			}
			for name, who := range map[string]*models.TeamUser{"owner": ownerMember, "admin": admin, "staff": staff} {
				if status, body := request(who, "tcp"); status != http.StatusOK {
					t.Errorf("%s: %d %v", name, status, body)
				}
			}
			// The request from before the change does not connect any more.
			if _, err := tunnels.GetReservedConnectionById(context.Background(), requested["connection_id"].(string)); !errors.Is(err, teamrules.ErrTCPAdminsOnly) {
				t.Errorf("connect after the change: %v", err)
			}
			now, err := tunnels.Members(context.Background(), []uint{ownerMember.ID, admin.ID, member.ID, staff.ID, 999})
			if err != nil || len(now) != 4 {
				t.Fatalf("members: %v, %v", now, err)
			}
			for id, entry := range now {
				if (entry.TCPRefused != nil) != (id == member.ID) || entry.TeamID != team.ID || entry.SecretKey == "" || entry.Refused != nil {
					t.Errorf("member %d: %+v", id, entry)
				}
			}
			if err := db.Model(member).Update("role", models.RoleAdmin).Error; err != nil {
				t.Fatal(err)
			}
			if status, _ := request(member, "tcp"); status != http.StatusOK {
				t.Errorf("a member who became admin: %d", status)
			}
		})
	}
}
