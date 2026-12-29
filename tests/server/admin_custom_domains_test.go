package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/amalshaji/portr/internal/server/admin/models"
)

func TestCustomDomainRoutes(t *testing.T) {
	const path = "/api/v1/custom-domains"
	for _, hosted := range []bool{false, true} {
		db, cleanup := NewTestDB(t)
		srv := NewTestServer(t, db)
		if hosted {
			srv = newHostedServer(t, db)
		}
		admin := CreateTestUser(t, db, "admin@example.com", false)
		team, _ := CreateTeamAndTeamUser(t, db, "Acme", admin, models.RoleAdmin)
		member := CreateTestUser(t, db, "member@example.com", false)
		if err := db.Create(&models.TeamUser{TeamID: team.ID, UserID: member.ID, Role: models.RoleMember}).Error; err != nil {
			t.Fatal(err)
		}
		adminSession, memberSession := CreateSessionForUser(t, db, admin), CreateSessionForUser(t, db, member)
		call := func(session *models.Session, method, path, body string, want int) map[string]any {
			t.Helper()
			status, response, _ := callJSON(t, srv, method, path, body, session, team.Slug)
			if status != want {
				t.Fatalf("hosted = %v, %s %s: %d %v, want %d", hosted, method, path, status, response, want)
			}
			return response
		}

		input := `{"domain":"dev.customer.com","subdomain":"acme"}`
		if body := call(adminSession, "POST", path, input, http.StatusBadRequest); body["code"] != "subdomain_not_reserved" {
			t.Fatalf("without a reservation: %v", body)
		}
		for _, name := range []string{"acme", "acme-2"} {
			call(adminSession, "POST", "/api/v1/reserved-subdomains", fmt.Sprintf(`{"subdomain":%q}`, name), http.StatusCreated)
		}
		call(memberSession, "POST", path, input, http.StatusForbidden)
		added := call(adminSession, "POST", path, input, http.StatusCreated)
		if added["status"] != "waiting" || added["subdomain"] != "acme" || added["zone"] != "customer.com" || !strings.Contains(added["cname_target"].(string), ".domains.") {
			t.Fatalf("added: %v", added)
		}

		if listed := call(memberSession, "GET", path, "", http.StatusOK); listed["count"] != 1.0 {
			t.Fatalf("a member sees %v", listed)
		}

		domainPath := fmt.Sprintf("%s/%v", path, added["id"])
		if body := call(adminSession, "PATCH", domainPath, `{"subdomain":"acme-2"}`, http.StatusOK); body["subdomain"] != "acme-2" {
			t.Fatalf("changed: %v", body)
		}
		for method, target := range map[string]string{"PATCH": domainPath, "POST": domainPath + "/verify", "DELETE": domainPath} {
			call(memberSession, method, target, "{}", http.StatusForbidden)
		}
		call(adminSession, "PATCH", domainPath, `{"subdomain":"other"}`, http.StatusBadRequest)
		subdomain := func() any {
			return call(adminSession, "GET", path, "", http.StatusOK)["data"].([]any)[0].(map[string]any)["subdomain"]
		}
		if got := subdomain(); got != "acme-2" {
			t.Fatalf("listed with %v", got)
		}
		// Releasing the subdomain leaves the address without one.
		call(adminSession, "DELETE", "/api/v1/reserved-subdomains/acme-2", "", http.StatusNoContent)
		if got := subdomain(); got != "" {
			t.Fatalf("still opens %v", got)
		}
		call(adminSession, "DELETE", domainPath, "", http.StatusNoContent)
		call(adminSession, "DELETE", domainPath, "", http.StatusNotFound)
		cleanup()
	}
}
