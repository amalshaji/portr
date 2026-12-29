package server_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/usage"
)

func TestStaffGiveTeamsAPlan(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newHostedServer(t, db)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, member := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	ownerSession := CreateSessionForUser(t, db, owner)
	staffSession := CreateSessionForUser(t, db, CreateTestUser(t, db, "staff@example.com", true))
	path := fmt.Sprintf("/api/v1/staff/teams/%d/plan", team.ID)
	tunnelStatus := func() int {
		status, _, _ := callJSON(t, srv, "POST", "/api/v1/connections/", fmt.Sprintf(`{"secret_key":%q,"connection_type":"tcp"}`, member.SecretKey), nil, "")
		return status
	}

	if _, body, _ := callJSON(t, srv, "GET", "/api/v1/team/plan", "", ownerSession, team.Slug); body["plan"] != nil || body["data"] != nil {
		t.Fatalf("a new team has a plan: %v", body)
	}
	if status, _, _ := callJSON(t, srv, "PUT", path, `{"plan":"team"}`, ownerSession, team.Slug); status != http.StatusForbidden {
		t.Fatalf("an owner gave their own team a plan: %d", status)
	}
	for name, input := range map[string]string{
		"unknown plan": `{"plan":"gold"}`,
		"past end":     fmt.Sprintf(`{"plan":"team","until":%q}`, time.Now().Add(-time.Hour).Format(time.RFC3339)),
	} {
		if status, _, _ := callJSON(t, srv, "PUT", path, input, staffSession, ""); status != http.StatusBadRequest {
			t.Errorf("%s: status %d", name, status)
		}
	}
	if status, _, _ := callJSON(t, srv, "PUT", "/api/v1/staff/teams/999/plan", `{"plan":"team"}`, staffSession, ""); status != http.StatusNotFound {
		t.Errorf("missing team: status %d", status)
	}
	if status := tunnelStatus(); status != http.StatusForbidden {
		t.Fatalf("a team without a plan got a tunnel: %d", status)
	}

	until := time.Now().Add(24 * time.Hour).Format(time.RFC3339)
	if status, body, _ := callJSON(t, srv, "PUT", path, fmt.Sprintf(`{"plan":"team","until":%q}`, until), staffSession, ""); status != http.StatusOK {
		t.Fatalf("give a plan: %d %v", status, body)
	}
	_, body, _ := callJSON(t, srv, "GET", "/api/v1/team/plan", "", ownerSession, team.Slug)
	plan, _ := body["plan"].(map[string]any)
	if plan["id"] != "team" || plan["max_tcp_tunnels"] != float64(5) || body["given"] != true || body["until"] == nil {
		t.Fatalf("plan as the owner sees it: %v", body)
	}
	if status := tunnelStatus(); status != http.StatusOK {
		t.Fatalf("a team with a plan was refused: %d", status)
	}

	traffic := models.UsageTeamDaily{TeamID: team.ID, Day: time.Now().In(usage.Zone(true)).Format(time.DateOnly), Bytes: 50_000_000_000}
	if err := db.Create(&traffic).Error; err != nil {
		t.Fatal(err)
	}
	_, body, _ = callJSON(t, srv, "GET", "/api/v1/team/plan", "", ownerSession, team.Slug)
	if data, _ := body["data"].(map[string]any); data["used"] != 5e10 || data["limit"] != 5e10 || data["period_end"] == nil {
		t.Fatalf("data as the owner sees it: %v", body)
	}
	if status := tunnelStatus(); status != http.StatusForbidden {
		t.Fatalf("a team that used all its data got a tunnel: %d", status)
	}

	if status, _, _ := callJSON(t, srv, "PUT", path, `{"plan":""}`, staffSession, ""); status != http.StatusOK {
		t.Fatalf("take the plan back: %d", status)
	}
	if status := tunnelStatus(); status != http.StatusForbidden {
		t.Fatalf("the plan outlived being taken back: %d", status)
	}

	// A failed payment shows until when tunnels stay open, and then that they
	// are paused. A plan from staff hides it.
	paidUntil := time.Now().Add(-24 * time.Hour).UTC()
	if err := db.Create(&models.Subscription{TeamID: team.ID, RazorpayID: "sub_late", Plan: "solo", Status: "pending", StatusAt: paidUntil, PaidUntil: &paidUntil}).Error; err != nil {
		t.Fatal(err)
	}
	getPlan := func() map[string]any {
		t.Helper()
		_, body, _ := callJSON(t, srv, "GET", "/api/v1/team/plan", "", ownerSession, team.Slug)
		return body
	}
	if body := getPlan(); body["overdue"] != true || body["pauses_at"] == nil || body["plan"] == nil {
		t.Fatalf("a late payment: %v", body)
	}
	db.Model(&models.Subscription{}).Where("razorpay_id = ?", "sub_late").Update("paid_until", paidUntil.Add(-8*24*time.Hour))
	if body := getPlan(); body["overdue"] != true || body["plan"] != nil {
		t.Fatalf("an unpaid team: %v", body)
	}
	callJSON(t, srv, "PUT", path, `{"plan":"team"}`, staffSession, "")
	if body := getPlan(); body["overdue"] != false || body["pauses_at"] != nil {
		t.Fatalf("a given plan: %v", body)
	}

	selfHosted := NewTestServer(t, db)
	if status, _, _ := callJSON(t, selfHosted, "PUT", path, `{"plan":"team"}`, staffSession, ""); status != http.StatusNotFound && status != http.StatusMethodNotAllowed {
		t.Errorf("a self-hosted server has the plan route: %d", status)
	}
	if status, _, _ := callJSON(t, selfHosted, "POST", "/api/v1/connections/", fmt.Sprintf(`{"secret_key":%q,"connection_type":"tcp"}`, member.SecretKey), nil, ""); status != http.StatusOK {
		t.Errorf("a self-hosted server asked for a plan: %d", status)
	}
}
