package server_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	serverAdmin "github.com/amalshaji/portr/internal/server/admin"
	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"gorm.io/gorm"
)

func newHostedServer(t *testing.T, db *gorm.DB) *serverAdmin.Server {
	t.Helper()
	return NewTestServerWithConfig(t, db, func(cfg *serverConfig.AdminConfig) {
		cfg.Hosted = true
		cfg.ReservedSubdomainLimit = 3
		cfg.Transport = serverConfig.TransportWebSocket
	})
}

func callJSON(t *testing.T, srv *serverAdmin.Server, method, path, body string, session *models.Session, teamSlug string) (int, map[string]any, *http.Response) {
	t.Helper()

	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if session != nil {
		req.Header.Set("Cookie", SessionCookieValue(session))
	}
	if teamSlug != "" {
		req.Header.Set("X-Team-Slug", teamSlug)
	}
	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	var decoded map[string]any
	_ = json.Unmarshal(raw, &decoded)
	return resp.StatusCode, decoded, resp
}

func TestHostedTeams_ShareNamesButNotAddresses(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newHostedServer(t, db)
	session := CreateSessionForUser(t, db, CreateTestUser(t, db, "dev@example.com", false))

	create := func(name string) string {
		t.Helper()
		status, body, _ := callJSON(t, srv, "POST", "/api/v1/team/", fmt.Sprintf(`{"name":%q}`, name), session, "")
		if status != http.StatusOK || body["name"] != name {
			t.Fatalf("create %q: status %d, body %v", name, status, body)
		}
		return body["slug"].(string)
	}

	for slug, want := range map[string]string{"acme-labs": "", "acme-labs ": "slug_invalid", "Acme": "slug_invalid", "report-abuse": "slug_taken"} {
		status, body, _ := callJSON(t, srv, "POST", "/api/v1/team/", fmt.Sprintf(`{"name":"Chosen","slug":%q}`, slug), session, "")
		if want == "" && (status != http.StatusOK || body["slug"] != slug) || want != "" && body["code"] != want {
			t.Errorf("chosen slug %q: status %d, body %v", slug, status, body)
		}
	}
	if _, body, _ := callJSON(t, srv, "POST", "/api/v1/team/", `{"name":"Again","slug":"acme-labs"}`, session, ""); body["code"] != "slug_taken" {
		t.Errorf("a used slug must be refused, got %v", body)
	}

	if slug := create("Acme"); slug != "acme" {
		t.Errorf("expected acme, got %q", slug)
	}
	for name, pattern := range map[string]string{
		"Acme":    `^acme-[0-9a-f]{6}$`,
		"API":     `^api-[0-9a-f]{6}$`,
		"പോർട്ടർ": `^team-[0-9a-f]{6}$`,
	} {
		if slug := create(name); !regexp.MustCompile(pattern).MatchString(slug) {
			t.Errorf("%s: slug %q does not match %s", name, slug, pattern)
		}
	}
	if status, _, _ := callJSON(t, srv, "POST", "/api/v1/team/", `{"name":"  "}`, session, ""); status != http.StatusBadRequest {
		t.Errorf("expected a blank name to be refused, got %d", status)
	}
}

func TestSelfHostedTeams_KeepUniqueNamesAndAdminCreator(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	session := CreateSessionForUser(t, db, CreateTestUser(t, db, "root@example.com", true))

	if status, body, _ := callJSON(t, srv, "POST", "/api/v1/team/", `{"name":"Acme"}`, session, ""); status != http.StatusOK {
		t.Fatalf("create team: status %d, body %v", status, body)
	}
	if _, body, _ := callJSON(t, srv, "GET", "/api/v1/user/me", "", session, "acme"); body["role"] != models.RoleAdmin {
		t.Fatalf("expected the creator to stay an admin, got %v", body["role"])
	}
	if status, _, _ := callJSON(t, srv, "POST", "/api/v1/team/", `{"name":"Acme"}`, session, ""); status != http.StatusBadRequest {
		t.Fatalf("expected a duplicate name to be refused, got %d", status)
	}
}

func TestHostedTeams_AdminsCannotAddAccountsDirectly(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newHostedServer(t, db)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, membership := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)

	status, _, _ := callJSON(t, srv, "POST", "/api/v1/team/add", `{"email":"victim@example.com","role":"member"}`, CreateSessionForUser(t, db, owner), team.Slug)
	if status != http.StatusForbidden {
		t.Errorf("expected the console to refuse, got %d", status)
	}
	resp := addUserWithToken(t, srv, membership.SecretKey, `{"email":"victim@example.com","team_slug":"acme"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("expected the API to refuse, got %d", resp.StatusCode)
	}
	if count := countUsers(t, db); count != 1 {
		t.Errorf("expected no new account, got %d users", count)
	}
}

func TestRemoveUser_ProtectsOwners(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newHostedServer(t, db)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, ownerMembership := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	admin := CreateTestUser(t, db, "admin@example.com", false)
	adminMembership := models.TeamUser{TeamID: team.ID, UserID: admin.ID, Role: models.RoleAdmin, Team: *team}
	if err := db.Omit("Team").Create(&adminMembership).Error; err != nil {
		t.Fatalf("create admin: %v", err)
	}
	ownerSession := CreateSessionForUser(t, db, owner)

	if status := removeTeamUser(t, srv, CreateSessionForUser(t, db, admin), ownerMembership); status != http.StatusForbidden {
		t.Errorf("expected an admin not to remove an owner, got %d", status)
	}
	if status := removeTeamUser(t, srv, ownerSession, ownerMembership); status != http.StatusBadRequest {
		t.Errorf("expected the last owner to stay, got %d", status)
	}
	if status := removeTeamUser(t, srv, ownerSession, &adminMembership); status != http.StatusOK {
		t.Errorf("expected the owner to remove an admin, got %d", status)
	}
	if err := db.First(&models.User{}, admin.ID).Error; err != nil {
		t.Errorf("expected a hosted account to outlive its team: %v", err)
	}
}

func TestHostedStats_HideTheServerFromTeams(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newHostedServer(t, db)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)

	status, body, _ := callJSON(t, srv, "GET", "/api/v1/config/stats", "", CreateSessionForUser(t, db, owner), team.Slug)
	if status != http.StatusOK || body["team_stats"] == nil || body["system_stats"] != nil {
		t.Fatalf("expected only team stats: status %d, body %v", status, body)
	}
	if stats := body["team_stats"].(map[string]any); stats["counts_traffic"] != true {
		t.Fatalf("expected the WebSocket transport to count traffic: %v", stats)
	}
}

func TestHosted_SignedInPersonCreatesAndOwnsATeam(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newHostedServer(t, db)
	session := CreateSessionForUser(t, db, CreateTestUser(t, db, "dev@example.com", false))

	if _, _, resp := callJSON(t, srv, "GET", "/", "", session, ""); resp.Header.Get("Location") != "/new-team" {
		t.Fatalf("expected a person without a team to be sent to /new-team, got %q", resp.Header.Get("Location"))
	}
	if status, _, _ := callJSON(t, srv, "GET", "/signup", "", nil, ""); status != http.StatusOK {
		t.Fatalf("expected the sign-up page to open signed out, got %d", status)
	}
	if _, _, resp := callJSON(t, srv, "GET", "/login", "", nil, ""); resp.Header.Get("Location") != "/" {
		t.Fatalf("expected /login to lead to the sign-in page, got %q", resp.Header.Get("Location"))
	}
	status, body, _ := callJSON(t, srv, "POST", "/api/v1/team/", `{"name":"Acme"}`, session, "")
	if status != http.StatusOK || body["slug"] != "acme" {
		t.Fatalf("create team: status %d, body %v", status, body)
	}
	if status, body, _ = callJSON(t, srv, "GET", "/api/v1/user/me", "", session, "acme"); status != http.StatusOK || body["role"] != models.RoleOwner {
		t.Fatalf("expected the creator to be owner: status %d, body %v", status, body)
	}
	// Owners can use everything that needs an admin.
	if status, body, _ = callJSON(t, srv, "PUT", "/api/v1/config/template", `{"template":""}`, session, "acme"); status != http.StatusOK {
		t.Fatalf("expected the owner to change team settings: status %d, body %v", status, body)
	}
	if status, _, _ = callJSON(t, srv, "POST", "/api/v1/team/", `{"name":"Stranger"}`, nil, ""); status != http.StatusUnauthorized {
		t.Fatalf("expected a visitor to be refused, got %d", status)
	}
}

func TestHosted_FirstVisitorDoesNotGetTheServer(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newHostedServer(t, db)

	_, config, _ := callJSON(t, srv, "GET", "/api/v1/auth/auth-config", "", nil, "")
	if config["hosted"] != true || config["is_first_signup"] != false {
		t.Fatalf("unexpected hosted config: %v", config)
	}
	status, _, _ := callJSON(t, srv, "POST", "/api/v1/auth/login", `{"email":"first@example.com","password":"password123"}`, nil, "")
	if status != http.StatusForbidden || countUsers(t, db) != 0 {
		t.Fatalf("expected no account to be created, got status %d", status)
	}
}

func TestSelfHosted_KeepsFirstSignupAndClosedTeamCreation(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)

	_, config, _ := callJSON(t, srv, "GET", "/api/v1/auth/auth-config", "", nil, "")
	if config["hosted"] != false || config["is_first_signup"] != true {
		t.Fatalf("unexpected self-hosted config: %v", config)
	}
	session := CreateSessionForUser(t, db, CreateTestUser(t, db, "member@example.com", false))
	if status, _, _ := callJSON(t, srv, "POST", "/api/v1/team/", `{"name":"Acme"}`, session, ""); status != http.StatusForbidden {
		t.Fatalf("expected only superusers to create teams, got %d", status)
	}
}

func TestHostedTeams_LimitsHowManyOnePersonCreates(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newHostedServer(t, db)
	session := CreateSessionForUser(t, db, CreateTestUser(t, db, "dev@example.com", false))

	for i := range 10 {
		if status, body, _ := callJSON(t, srv, "POST", "/api/v1/team/", fmt.Sprintf(`{"name":"Team %d"}`, i), session, ""); status != http.StatusOK {
			t.Fatalf("team %d: status %d, body %v", i, status, body)
		}
	}
	if status, _, _ := callJSON(t, srv, "POST", "/api/v1/team/", `{"name":"One more"}`, session, ""); status != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", status)
	}
}

func TestHosted_ChangesOnlyComeFromTheConfiguredAddress(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	user := CreateTestUser(t, db, "root@example.com", true)
	session := CreateSessionForUser(t, db, user)

	for _, tt := range []struct {
		srv    *serverAdmin.Server
		origin string
		want   int
	}{
		{newHostedServer(t, db), "http://localhost:8000", http.StatusOK},
		{newHostedServer(t, db), "http://other.example.com", http.StatusForbidden},
		{NewTestServer(t, db), "http://other.example.com", http.StatusOK},
	} {
		req := httptest.NewRequest("PATCH", "/api/v1/user/me/update", strings.NewReader(`{"first_name":"Ada"}`))
		req.Host = "other.example.com"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Cookie", SessionCookieValue(session))
		asDashboardPage(req)
		req.Header.Set("Origin", tt.origin)
		resp, err := tt.srv.App().Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != tt.want {
			t.Errorf("origin %s: got %d, want %d", tt.origin, resp.StatusCode, tt.want)
		}
	}
}

func TestHostedReservations_BelongToTheTeam(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newHostedServer(t, db)
	const path = "/api/v1/reserved-subdomains/"

	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, ownerMembership := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	ownerSession := CreateSessionForUser(t, db, owner)
	addMember := func(email string) (*models.TeamUser, *models.Session) {
		user := CreateTestUser(t, db, email, false)
		membership := createTeamMembership(t, db, user, team, models.RoleMember)
		return membership, CreateSessionForUser(t, db, user)
	}
	leaver, leaverSession := addMember("leaver@example.com")
	teammate, teammateSession := addMember("teammate@example.com")
	outsider := CreateTestUser(t, db, "outsider@example.com", false)
	otherTeam, outsiderMembership := CreateTeamAndTeamUser(t, db, "Other", outsider, models.RoleOwner)
	givePlan(t, db, team, models.PlanTeam)
	givePlan(t, db, otherTeam, models.PlanTeam)

	if status, body, _ := callJSON(t, srv, "POST", path, `{"subdomain":"shop"}`, leaverSession, team.Slug); status != http.StatusCreated {
		t.Fatalf("reserve: status %d, body %v", status, body)
	}
	if status, _, _ := callJSON(t, srv, "DELETE", path+"shop", "", teammateSession, team.Slug); status != http.StatusForbidden {
		t.Errorf("expected a member not to release a teammate's name, got %d", status)
	}

	leaver.Team = *team
	if status := removeTeamUser(t, srv, ownerSession, leaver); status != http.StatusOK {
		t.Fatalf("remove member: status %d", status)
	}
	_, list, _ := callJSON(t, srv, "GET", path, "", teammateSession, team.Slug)
	if list["count"] != float64(1) {
		t.Fatalf("expected the team to keep the name after its member left: %v", list)
	}

	blocked := createHTTPConnectionRequest(t, srv, outsiderMembership.SecretKey, "shop")
	defer blocked.Body.Close()
	if blocked.StatusCode != http.StatusConflict {
		t.Errorf("expected another team to be refused, got %d", blocked.StatusCode)
	}
	allowed := createHTTPConnectionRequest(t, srv, teammate.SecretKey, "shop")
	defer allowed.Body.Close()
	if allowed.StatusCode != http.StatusOK {
		t.Errorf("expected a teammate to use the name, got %d", allowed.StatusCode)
	}

	if status, _, _ := callJSON(t, srv, "DELETE", path+"shop", "", ownerSession, ownerMembership.Team.Slug); status != http.StatusNoContent {
		t.Errorf("expected the owner to release the name, got %d", status)
	}
}

func TestSelfHostedReservations_AreReleasedWhenTheMemberLeaves(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)
	admin := CreateTestUser(t, db, "admin@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", admin, models.RoleAdmin)
	member := createTeamMembership(t, db, CreateTestUser(t, db, "member@example.com", false), team, models.RoleMember)
	if err := db.Create(&models.SubdomainReservation{Subdomain: "shop", TeamID: team.ID, TeamUserID: &member.ID}).Error; err != nil {
		t.Fatalf("reserve: %v", err)
	}

	member.Team = *team
	if status := removeTeamUser(t, srv, CreateSessionForUser(t, db, admin), member); status != http.StatusOK {
		t.Fatalf("remove member: status %d", status)
	}
	var count int64
	if err := db.Model(&models.SubdomainReservation{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("expected the name to be free, got %d reservations, error %v", count, err)
	}
}

func TestBlockedNames_OnlyOnHostedServers(t *testing.T) {
	for _, hosted := range []bool{true, false} {
		db, cleanup := NewTestDB(t)
		srv := NewTestServer(t, db)
		if hosted {
			srv = newHostedServer(t, db)
		}
		user := CreateTestUser(t, db, "owner@example.com", false)
		team, member := CreateTeamAndTeamUser(t, db, "Acme", user, models.RoleAdmin)
		if hosted {
			givePlan(t, db, team, models.PlanTeam)
		}
		session := CreateSessionForUser(t, db, user)
		reserve := func(name string) (int, map[string]any) {
			status, body, _ := callJSON(t, srv, "POST", "/api/v1/reserved-subdomains/", fmt.Sprintf(`{"subdomain":%q}`, name), session, team.Slug)
			return status, body
		}
		open := func(name string) (int, map[string]any) {
			status, body, _ := callJSON(t, srv, "POST", "/api/v1/connections/", fmt.Sprintf(`{"secret_key":%q,"connection_type":"http","subdomain":%q}`, member.SecretKey, name), nil, "")
			return status, body
		}

		for path, call := range map[string]func(string) (int, map[string]any){"reserve": reserve, "open": open} {
			// Names are normalized before the check.
			status, body := call(" PayPal-Login ")
			if hosted && (status != http.StatusBadRequest || body["code"] != "subdomain_blocked" || body["message"] == "") {
				t.Errorf("%s: expected a hosted server to block the name, got %d %v", path, status, body)
			}
			if !hosted && status >= 300 {
				t.Errorf("%s: expected a self-hosted server to allow the name, got %d %v", path, status, body)
			}
			if status, body := call("acme-shop"); status >= 300 {
				t.Errorf("%s: expected an ordinary name to work, got %d %v", path, status, body)
			}
		}

		// Staff can use a blocked name, for example for a monitoring tunnel.
		if hosted {
			db.Model(user).Update("is_superuser", true)
			for path, call := range map[string]func(string) (int, map[string]any){"reserve": reserve, "open": open} {
				if status, body := call("uptime"); status >= 300 {
					t.Errorf("%s: expected staff to use a blocked name, got %d %v", path, status, body)
				}
			}
			db.Model(user).Update("is_superuser", false)
			if status, _ := open("uptime"); status != http.StatusBadRequest {
				t.Errorf("expected uptime to be blocked for customers, got %d", status)
			}
		}

		// The config that new users download has to work as it is.
		_, body, _ := callJSON(t, srv, "POST", "/api/v1/config/download", fmt.Sprintf(`{"secret_key":%q}`, member.SecretKey), nil, "")
		name := "portr"
		if hosted {
			name = "acme-dev"
		}
		if message, _ := body["message"].(string); !strings.Contains(message, "subdomain: "+name+"\n") {
			t.Errorf("hosted = %v: expected the example to use %s: %s", hosted, name, message)
		}
		if status, body := open(name); status != http.StatusOK {
			t.Errorf("hosted = %v: example name does not open: %d %v", hosted, status, body)
		}
		cleanup()
	}
}

func TestPasswords_OnlyOnSelfHostedServers(t *testing.T) {
	for _, hosted := range []bool{true, false} {
		db, cleanup := NewTestDB(t)
		srv := NewTestServer(t, db)
		if hosted {
			srv = newHostedServer(t, db)
		}
		user := CreateTestUser(t, db, "staff@example.com", true)
		team, membership := CreateTeamAndTeamUser(t, db, "Acme", user, models.RoleAdmin)
		session := CreateSessionForUser(t, db, user)

		_, config, _ := callJSON(t, srv, "GET", "/api/v1/auth/auth-config", "", nil, "")
		if config["password_enabled"] == hosted {
			t.Errorf("hosted = %v: unexpected config %v", hosted, config)
		}

		for _, action := range []struct{ method, path, body string }{
			{"POST", "/api/v1/auth/login", `{"email":"staff@example.com","password":"password123"}`},
			{"PATCH", "/api/v1/user/me/change-password", `{"current_password":"password123","password":"password456"}`},
			{"POST", fmt.Sprintf("/api/v1/team/users/%d/reset-password", membership.ID), `{}`},
		} {
			status, body, _ := callJSON(t, srv, action.method, action.path, action.body, session, team.Slug)
			if hosted && (status != http.StatusForbidden || body["code"] != "passwords_disabled") {
				t.Errorf("%s: expected a hosted server to refuse, got %d %v", action.path, status, body)
			}
			if !hosted && body["code"] == "passwords_disabled" {
				t.Errorf("%s: expected a self-hosted server to keep passwords", action.path)
			}
		}

		// An address alone never gets a code.
		if status, _, _ := callJSON(t, srv, "POST", "/api/v1/auth/code", `{"email":"dev@example.com"}`, nil, ""); status == http.StatusOK {
			t.Errorf("hosted = %v: sent a code without GitHub or Google", hosted)
		}
		cleanup()
	}
}

func TestAccountRoutes(t *testing.T) {
	for _, hosted := range []bool{false, true} {
		db, cleanup := NewTestDB(t)
		srv := NewTestServer(t, db)
		if hosted {
			srv = newHostedServer(t, db)
		}
		session := CreateSessionForUser(t, db, CreateTestUser(t, db, "dev@example.com", false))

		status, body, _ := callJSON(t, srv, "GET", "/api/v1/user/me/identities", "", session, "")
		if status != http.StatusOK || body["can_disconnect"] == hosted {
			t.Errorf("hosted = %v: identities answered %d %v", hosted, status, body)
		}
		if status, _, _ := callJSON(t, srv, "GET", "/api/v1/user/me/identities", "", nil, ""); status != http.StatusUnauthorized {
			t.Errorf("hosted = %v: signed out got %d", hosted, status)
		}
		// Only hosted servers can check a new address.
		status, _, _ = callJSON(t, srv, "POST", "/api/v1/user/me/email", `{"email":"new@example.com"}`, session, "")
		if (status == http.StatusOK) != hosted {
			t.Errorf("hosted = %v: changing the address answered %d", hosted, status)
		}
		cleanup()
	}
}
