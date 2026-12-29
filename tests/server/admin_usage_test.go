package server_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
)

func TestUsage_OnlyTheTeamsOwnNumbers(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	member, stranger := CreateTestUser(t, db, "member@example.com", false), CreateTestUser(t, db, "stranger@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", member, models.RoleMember)
	other, _ := CreateTeamAndTeamUser(t, db, "Other", stranger, models.RoleOwner)
	today := time.Now().UTC().Format(time.DateOnly)
	for id, requests := range map[uint]int64{team.ID: 3, other.ID: 40} {
		row := &models.UsageDaily{TeamID: id, Day: today, Address: "shop", UserID: member.ID, UsageCounts: models.UsageCounts{Requests: requests, Bytes: requests}}
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	session := CreateSessionForUser(t, db, member)
	status, body, _ := callJSON(t, srv, "GET", "/api/v1/usage?group=person", "", session, team.Slug)
	total, _ := body["total"].(map[string]any)
	rows, _ := body["rows"].([]any)
	if status != http.StatusOK || total["requests"] != float64(3) || len(rows) != 1 {
		t.Fatalf("own team: %d %v", status, body)
	}
	if person, _ := rows[0].(map[string]any)["person"].(map[string]any); person["email"] != member.Email {
		t.Fatalf("person: %v", rows[0])
	}
	if status, _, _ := callJSON(t, srv, "GET", "/api/v1/usage", "", session, other.Slug); status < 400 {
		t.Errorf("another team's numbers: %d", status)
	}
	if status, _, _ := callJSON(t, srv, "GET", "/api/v1/usage", "", nil, team.Slug); status < 400 {
		t.Errorf("signed out: %d", status)
	}
	for _, query := range []string{"range=1y", "group=visitor", "type=udp", "type=tcp&address=shop"} {
		if status, _, _ := callJSON(t, srv, "GET", "/api/v1/usage?"+query, "", session, team.Slug); status != http.StatusBadRequest {
			t.Errorf("%s: %d", query, status)
		}
	}
}
