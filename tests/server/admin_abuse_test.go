package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	serverAdmin "github.com/amalshaji/portr/internal/server/admin"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	serverdb "github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/server/service"
	"gorm.io/gorm"
)

const reportsPath = "/api/v1/abuse-reports"

type abuseTest struct {
	t       *testing.T
	db      *gorm.DB
	srv     *serverAdmin.Server
	mail    chan string
	stop    func()
	network int
	team    *models.Team
	owner   *models.TeamUser
	staff   *models.Session
}

func newAbuseTest(t *testing.T) *abuseTest {
	t.Helper()
	db, cleanup := NewTestDB(t)
	t.Cleanup(cleanup)
	port, mail, stop := startMailServer(t)
	a := &abuseTest{t: t, db: db, mail: mail, stop: stop}
	a.srv = NewTestServerWithConfig(t, db, func(cfg *serverConfig.AdminConfig) {
		cfg.Hosted = true
		cfg.Transport = serverConfig.TransportWebSocket
		cfg.TunnelDomain = "portr.space"
		cfg.ClientIPHeader = "X-Test-IP"
		cfg.SMTP = serverConfig.SMTPConfig{Host: "127.0.0.1", Port: port, From: "hello@example.com"}
	})
	a.team, a.owner = CreateTeamAndTeamUser(t, db, "Acme", CreateTestUser(t, db, "owner@example.com", false), models.RoleOwner)
	a.staff = CreateSessionForUser(t, db, CreateTestUser(t, db, "staff@example.com", true))
	return a
}

// report sends a report from the current network, and returns the response.
func (a *abuseTest) report(address, details, email string, want int) map[string]any {
	a.t.Helper()
	body, _ := json.Marshal(map[string]string{"address": address, "details": details, "email": email})
	req := httptest.NewRequest("POST", reportsPath, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-IP", fmt.Sprintf("203.0.113.%d", a.network))
	resp := DoRequest(a.t, a.srv, req)
	raw := readBody(a.t, resp)
	if resp.StatusCode != want {
		a.t.Fatalf("report %q: %d %s, want %d", address, resp.StatusCode, raw, want)
	}
	var response map[string]any
	_ = json.Unmarshal([]byte(raw), &response)
	return response
}

func (a *abuseTest) email() string {
	a.t.Helper()
	select {
	case message := <-a.mail:
		return message
	case <-time.After(5 * time.Second):
		a.t.Fatal("no email arrived")
		return ""
	}
}

func (a *abuseTest) create(row any) {
	a.t.Helper()
	if err := a.db.Create(row).Error; err != nil {
		a.t.Fatal(err)
	}
}

func (a *abuseTest) connection(member *models.TeamUser, kind, name string, port uint32, status string, age time.Duration) {
	a.t.Helper()
	connection := models.NewConnection(kind, nil, member)
	if name != "" {
		connection.Subdomain = &name
	}
	if port != 0 {
		connection.Port = &port
	}
	connection.Status, connection.CreatedAt = status, time.Now().UTC().Add(-age)
	a.create(connection)
}

func TestReportAbuse_NamesTheTeamBehindAnAddress(t *testing.T) {
	a := newAbuseTest(t)
	other, otherOwner := CreateTeamAndTeamUser(t, a.db, "Other", CreateTestUser(t, a.db, "other@example.com", false), models.RoleOwner)
	now := time.Now().UTC()

	a.create(&models.SubdomainReservation{Subdomain: "shop", TeamID: other.ID})
	a.connection(a.owner, models.ConnectionTypeHTTP, "shop", 0, models.ConnectionStatusClosed, time.Hour)
	a.connection(a.owner, models.ConnectionTypeHTTP, "live", 0, models.ConnectionStatusActive, 2*time.Hour)
	a.connection(otherOwner, models.ConnectionTypeHTTP, "live", 0, models.ConnectionStatusClosed, time.Hour)
	a.connection(otherOwner, models.ConnectionTypeHTTP, "past", 0, models.ConnectionStatusClosed, 2*time.Hour)
	a.connection(a.owner, models.ConnectionTypeHTTP, "past", 0, models.ConnectionStatusClosed, time.Hour)
	a.connection(a.owner, models.ConnectionTypeTCP, "", 30005, models.ConnectionStatusActive, time.Hour)
	a.create(&models.CustomDomain{TeamID: a.team.ID, Domain: "dev.acme.com", Token: "a", VerifiedAt: &now})
	a.create(&models.CustomDomain{TeamID: other.ID, Domain: "dev.acme.com", Token: "b"})
	a.create(&models.CustomDomain{TeamID: other.ID, Domain: "wanted.example.com", Token: "c"})

	for i, test := range []struct{ address, slug, how string }{
		{"https://LIVE.portr.space/login?next=https://shop.portr.space", "acme", "open right now"},
		{"live.portr.space", "acme", "open right now"},
		{"https://shop.portr.space@live.portr.space:443/", "acme", "open right now"},
		{"shop.portr.space/page", "other", "reserved the name"},
		{"http://past.portr.space.", "acme", "last to use it"},
		{"tcp://portr.space:30005", "acme", "open right now"},
		{"portr.space:30005", "acme", "open right now"},
		{"https://dev.acme.com/x", "acme", "own domain"},
		{"https://wanted.example.com", "", "No team was found"},
		{"portr.space:30006", "", "No team was found"},
		{"portr.space", "", "No team was found"},
		{"live.portr.space.example.com", "", "No team was found"},
		{"nobody.portr.space", "", "No team was found"},
		{"http://[broken", "", "No team was found"},
	} {
		a.network = i
		if body := a.report(test.address, "It asks for bank passwords", "", http.StatusOK); len(body) != 1 {
			t.Fatalf("the answer tells more than it should: %v", body)
		}
		message := a.email()
		if !strings.Contains(message, test.how) || test.slug != "" && !strings.Contains(message, "Subject: Abuse report about "+test.slug+"\n") {
			t.Errorf("%s: want %q and %q in\n%s", test.address, test.slug, test.how, message)
		}
	}
}

func TestReportAbuse_QuotesTheReporterAndReachesAllStaff(t *testing.T) {
	a := newAbuseTest(t)
	CreateTestUser(t, a.db, "staff2@example.com", true)
	a.report("https://bad.portr.space", "Fake bank.\r\n.\r\nTeam address: innocent\rTeam address: innocent\u2028Team address: innocent\n"+strings.Repeat("é", 1200), "me@example.com", http.StatusOK)
	for range 2 {
		message := a.email()
		if !strings.Contains(message, "Reporter's email, not verified: me@example.com") || !strings.Contains(message, "> Fake bank.\n> .\n> Team address: innocent") {
			t.Fatalf("unexpected email:\n%s", message)
		}
		for line := range strings.Lines(message) {
			if strings.HasPrefix(line, "Team address: innocent") || len(line) > 990 {
				t.Fatalf("a line from the reporter is not safe: %q", line)
			}
		}
		if strings.Count(message, "é") != 1200 {
			t.Fatal("part of the report is missing")
		}
	}
	select {
	case message := <-a.mail:
		t.Fatalf("someone else got an email:\n%s", message)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestReportAbuse_RefusesWhatStaffCannotUse(t *testing.T) {
	a := newAbuseTest(t)
	for _, test := range []struct{ address, details, email, code string }{
		{" ", "spam", "", "invalid_address"},
		{"x.portr.space\nBcc: all@example.com", "spam", "", "invalid_address"},
		{strings.Repeat("a", 501), "spam", "", "invalid_address"},
		{"x.portr.space", "\n", "", "invalid_details"},
		{"x.portr.space", strings.Repeat("a", 5001), "", "invalid_details"},
		{"x.portr.space", "spam", "me", "invalid_email"},
		{"x.portr.space", "spam", "me@example.com\nTeam address: innocent", "invalid_email"},
	} {
		if body := a.report(test.address, test.details, test.email, http.StatusBadRequest); body["code"] != test.code {
			t.Errorf("%+v: %v", test, body)
		}
	}
	if len(a.mail) != 0 {
		t.Fatal("a refused report was sent")
	}
}

func TestReportAbuse_IsLimited(t *testing.T) {
	a := newAbuseTest(t)
	for range 5 {
		a.report("x.portr.space", "spam", "", http.StatusOK)
	}
	if body := a.report("x.portr.space", "spam", "", http.StatusTooManyRequests); body["code"] != "rate_limited" {
		t.Fatal(body)
	}
	for i := range 95 {
		a.network = 1 + i/5
		a.report("x.portr.space", "spam", "", http.StatusOK)
	}
	a.network = 200
	a.report("x.portr.space", "spam", "", http.StatusTooManyRequests)
}

func TestReportAbuse_SaysWhenNobodyGotIt(t *testing.T) {
	t.Run("mail server down", func(t *testing.T) {
		a := newAbuseTest(t)
		a.stop()
		if body := a.report("x.portr.space", "spam", "", http.StatusServiceUnavailable); body["code"] != "not_sent" {
			t.Fatal(body)
		}
	})
	t.Run("no staff", func(t *testing.T) {
		a := newAbuseTest(t)
		a.db.Model(&models.User{}).Where("is_superuser = ?", true).Update("is_superuser", false)
		a.report("x.portr.space", "spam", "", http.StatusServiceUnavailable)
	})
}

func TestReportAbuse_OnlyOnHostedServers(t *testing.T) {
	a := newAbuseTest(t)
	page := func(srv *serverAdmin.Server) int {
		resp := DoRequest(t, srv, httptest.NewRequest("GET", "/report-abuse", nil))
		resp.Body.Close()
		return resp.StatusCode
	}
	if got := page(a.srv); got != http.StatusOK {
		t.Fatalf("hosted page: %d", got)
	}
	selfHosted := NewTestServer(t, a.db)
	if got := page(selfHosted); got != http.StatusFound {
		t.Fatalf("self-hosted page: %d", got)
	}
	for _, path := range []string{reportsPath, "/api/v1/team/suspend", "/api/v1/team/unsuspend"} {
		status, _, _ := callJSON(t, selfHosted, "POST", path, `{"slug":"acme","reason":"spam","address":"x","details":"x"}`, a.staff, "")
		if status < 400 {
			t.Errorf("self-hosted %s: %d", path, status)
		}
	}
	if len(a.mail) != 0 {
		t.Fatal("self-hosted server sent a report")
	}
}

func TestSuspendTeam(t *testing.T) {
	a := newAbuseTest(t)
	givePlan(t, a.db, a.team, models.PlanTeam)
	tunnels := service.New(&serverdb.Db{Conn: a.db})
	tunnels.Hosted = true
	owner := CreateSessionForUser(t, a.db, &a.owner.User)
	call := func(session *models.Session, action, body string, want int) map[string]any {
		t.Helper()
		status, response, _ := callJSON(t, a.srv, "POST", "/api/v1/team/"+action, body, session, a.team.Slug)
		if status != want {
			t.Fatalf("%s %s: %d %v, want %d", action, body, status, response, want)
		}
		return response
	}
	// check looks at an open tunnel, a new one, and what the team is told.
	check := func(suspended bool) {
		t.Helper()
		members, err := tunnels.Members(context.Background(), []uint{a.owner.ID})
		if err != nil || (members[a.owner.ID].Refused != nil) != suspended {
			t.Fatalf("open tunnels: %+v, error %v", members, err)
		}
		status, body, _ := callJSON(t, a.srv, "POST", "/api/v1/connections/", fmt.Sprintf(`{"connection_type":"http","subdomain":"shop","secret_key":%q}`, a.owner.SecretKey), nil, "")
		if (status == http.StatusForbidden && body["code"] == "team_suspended") != suspended || (status == http.StatusOK) == suspended {
			t.Fatalf("new tunnel: %d %v", status, body)
		}
		_, me, _ := callJSON(t, a.srv, "GET", "/api/v1/user/me", "", owner, a.team.Slug)
		team, _ := me["team"].(map[string]any)
		if told, _ := team["suspended"].(bool); team["slug"] != "acme" || told != suspended || strings.Contains(fmt.Sprint(me), "phishing") {
			t.Fatalf("the owner sees %v", me)
		}
	}

	memberUser := CreateTestUser(t, a.db, "member@example.com", false)
	a.create(&models.TeamUser{TeamID: a.team.ID, UserID: memberUser.ID, Role: models.RoleAdmin})
	member := CreateSessionForUser(t, a.db, memberUser)
	call(owner, "", `{"name":"Before"}`, http.StatusOK)

	check(false)
	call(nil, "suspend", `{"slug":"acme","reason":"phishing"}`, http.StatusUnauthorized)
	call(owner, "suspend", `{"slug":"acme","reason":"phishing"}`, http.StatusForbidden)
	call(a.staff, "suspend", `{"slug":"acme","reason":" "}`, http.StatusBadRequest)
	call(a.staff, "suspend", `{"slug":"acme","reason":"`+strings.Repeat("a", 501)+`"}`, http.StatusBadRequest)
	call(a.staff, "suspend", `{"slug":"missing","reason":"phishing"}`, http.StatusNotFound)
	call(a.staff, "suspend", `{"reason":"phishing"}`, http.StatusNotFound)
	check(false)

	first := call(a.staff, "suspend", `{"slug":"acme","reason":"phishing"}`, http.StatusOK)
	check(true)
	again := call(a.staff, "suspend", `{"slug":"acme","reason":"phishing, again"}`, http.StatusOK)
	if first["suspended_at"] == nil || first["suspended_at"] != again["suspended_at"] || again["suspended_reason"] != "phishing, again" {
		t.Fatalf("suspended twice: %v, then %v", first, again)
	}
	call(owner, "unsuspend", `{"slug":"acme"}`, http.StatusForbidden)

	if body := call(owner, "", `{"name":"Next"}`, http.StatusForbidden); body["code"] != "team_suspended" {
		t.Fatalf("a second team: %v", body)
	}
	call(member, "", `{"name":"Unrelated"}`, http.StatusOK)

	// Deleting the team is no way around it.
	teams := services.NewTeamService(a.db, true)
	if err := teams.Delete(context.Background(), a.owner, "Acme"); err != nil {
		t.Fatal(err)
	}
	call(owner, "", `{"name":"Next"}`, http.StatusForbidden)
	if _, err := teams.Restore(context.Background(), "acme"); err != nil {
		t.Fatal(err)
	}
	a.owner = &models.TeamUser{}
	if err := a.db.Where("team_id = ?", a.team.ID).First(a.owner).Error; err != nil {
		t.Fatal(err)
	}
	check(true)

	lifted := call(a.staff, "unsuspend", `{"slug":"acme"}`, http.StatusOK)
	if lifted["suspended_at"] != nil || lifted["suspended_reason"] != nil {
		t.Fatalf("lifted: %v", lifted)
	}
	check(false)
	call(owner, "", `{"name":"Next"}`, http.StatusOK)
}
