package server_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"regexp"
	"strings"
	"testing"
	"time"

	serverAdmin "github.com/amalshaji/portr/internal/server/admin"
	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"gorm.io/gorm"
)

// startMailServer accepts mail on localhost and returns each message.
func startMailServer(t *testing.T) (int, <-chan string) {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { listener.Close() })
	messages := make(chan string, 10)

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				text := textproto.NewConn(conn)
				_ = text.PrintfLine("220 test")
				for {
					line, err := text.ReadLine()
					if err != nil {
						return
					}
					switch command := strings.ToUpper(line); {
					case command == "DATA":
						_ = text.PrintfLine("354 go")
						body, err := text.ReadDotBytes()
						if err != nil {
							return
						}
						messages <- string(body)
						_ = text.PrintfLine("250 ok")
					case command == "QUIT":
						_ = text.PrintfLine("221 bye")
						return
					default:
						_ = text.PrintfLine("250 ok")
					}
				}
			}()
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, messages
}

func newHostedServer(t *testing.T, db *gorm.DB) (*serverAdmin.Server, <-chan string) {
	t.Helper()

	port, messages := startMailServer(t)
	srv := NewTestServerWithConfig(t, db, func(cfg *serverConfig.AdminConfig) {
		cfg.Hosted = true
		cfg.ReservedSubdomainLimit = 3
		cfg.Transport = serverConfig.TransportWebSocket
		cfg.SMTP = serverConfig.SMTPConfig{Host: "127.0.0.1", Port: port, From: "Portr <hello@example.com>"}
	})
	return srv, messages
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

func nextMessage(t *testing.T, messages <-chan string) string {
	t.Helper()
	select {
	case message := <-messages:
		return message
	case <-time.After(5 * time.Second):
		t.Fatal("no email arrived")
		return ""
	}
}

var signupToken = regexp.MustCompile(`/signup/complete#token=([0-9a-f]{64})`)

func requestSignupToken(t *testing.T, srv *serverAdmin.Server, messages <-chan string, email string) string {
	t.Helper()
	if status, body, _ := callJSON(t, srv, "POST", "/api/v1/auth/signup", fmt.Sprintf(`{"email":%q}`, email), nil, ""); status != http.StatusOK {
		t.Fatalf("start signup: status %d, body %v", status, body)
	}
	match := signupToken.FindStringSubmatch(nextMessage(t, messages))
	if match == nil {
		t.Fatal("expected a signup link in the email")
	}
	return match[1]
}

func TestHostedSignup_StrangerBecomesTeamOwner(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv, messages := newHostedServer(t, db)

	token := requestSignupToken(t, srv, messages, "Dev@Example.com")
	if count := countUsers(t, db); count != 0 {
		t.Fatalf("expected no account before the link is opened, got %d", count)
	}

	complete := fmt.Sprintf(`{"token":%q,"password":"password123"}`, token)
	status, body, resp := callJSON(t, srv, "POST", "/api/v1/auth/signup/complete", complete, nil, "")
	if status != http.StatusOK || body["redirect_to"] != "/new-team" {
		t.Fatalf("complete signup: status %d, body %v", status, body)
	}
	if !strings.Contains(resp.Header.Get("Set-Cookie"), "portr_session=") {
		t.Fatal("expected to be signed in after signup")
	}

	var user models.User
	if err := db.Where("email = ?", "dev@example.com").First(&user).Error; err != nil {
		t.Fatalf("load user: %v", err)
	}
	if user.IsSuperuser {
		t.Fatal("the first hosted account must not control the server")
	}

	if status, _, _ := callJSON(t, srv, "POST", "/api/v1/auth/signup/complete", complete, nil, ""); status != http.StatusBadRequest {
		t.Fatalf("expected a used link to be refused, got %d", status)
	}

	session := CreateSessionForUser(t, db, &user)
	if _, _, resp := callJSON(t, srv, "GET", "/", "", session, ""); resp.Header.Get("Location") != "/new-team" {
		t.Fatalf("expected a person without a team to be sent to /new-team, got %q", resp.Header.Get("Location"))
	}

	status, body, _ = callJSON(t, srv, "POST", "/api/v1/team/", `{"name":"Acme"}`, session, "")
	if status != http.StatusOK || body["slug"] != "acme" {
		t.Fatalf("create team: status %d, body %v", status, body)
	}
	status, body, _ = callJSON(t, srv, "GET", "/api/v1/user/me", "", session, "acme")
	if status != http.StatusOK || body["role"] != models.RoleOwner {
		t.Fatalf("expected the creator to be owner: status %d, body %v", status, body)
	}
	// Owners can use everything that needs an admin.
	if status, body, _ = callJSON(t, srv, "PUT", "/api/v1/config/template", `{"template":""}`, session, "acme"); status != http.StatusOK {
		t.Fatalf("expected the owner to change team settings: status %d, body %v", status, body)
	}
}

func TestHostedSignup_ExistingAddressIsOnlyToldByEmail(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv, messages := newHostedServer(t, db)
	CreateTestUser(t, db, "known@example.com", false)

	knownStatus, knownBody, _ := callJSON(t, srv, "POST", "/api/v1/auth/signup", `{"email":"known@example.com"}`, nil, "")
	message := nextMessage(t, messages)
	if !strings.Contains(message, "already has an account") || signupToken.MatchString(message) {
		t.Fatalf("unexpected email to an existing account:\n%s", message)
	}
	newStatus, newBody, _ := callJSON(t, srv, "POST", "/api/v1/auth/signup", `{"email":"new@example.com"}`, nil, "")
	if knownStatus != newStatus || fmt.Sprint(knownBody) != fmt.Sprint(newBody) {
		t.Fatalf("responses reveal who has an account: %d %v, %d %v", knownStatus, knownBody, newStatus, newBody)
	}

	_, wrongPassword, _ := callJSON(t, srv, "POST", "/api/v1/auth/login", `{"email":"known@example.com","password":"wrongpassword"}`, nil, "")
	_, noAccount, _ := callJSON(t, srv, "POST", "/api/v1/auth/login", `{"email":"nobody@example.com","password":"wrongpassword"}`, nil, "")
	if fmt.Sprint(wrongPassword) != fmt.Sprint(noAccount) {
		t.Fatalf("login reveals who has an account: %v, %v", wrongPassword, noAccount)
	}
}

func TestHostedSignup_LimitsEmailToOneAddress(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv, messages := newHostedServer(t, db)

	for range 3 {
		if status, body, _ := callJSON(t, srv, "POST", "/api/v1/auth/signup", `{"email":"dev@example.com"}`, nil, ""); status != http.StatusOK {
			t.Fatalf("start signup: status %d, body %v", status, body)
		}
	}
	nextMessage(t, messages)
	select {
	case <-messages:
		t.Fatal("expected one email for repeated requests")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestHostedSignup_RejectsExpiredLinkAndShortPassword(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv, messages := newHostedServer(t, db)
	token := requestSignupToken(t, srv, messages, "dev@example.com")

	status, body, _ := callJSON(t, srv, "POST", "/api/v1/auth/signup/complete", fmt.Sprintf(`{"token":%q,"password":"short"}`, token), nil, "")
	if status != http.StatusBadRequest || body["password"] == nil {
		t.Fatalf("expected a password error, got %d %v", status, body)
	}

	if err := db.Model(&models.EmailToken{}).Where("1 = 1").Update("expires_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatalf("expire token: %v", err)
	}
	status, _, _ = callJSON(t, srv, "POST", "/api/v1/auth/signup/complete", fmt.Sprintf(`{"token":%q,"password":"password123"}`, token), nil, "")
	if status != http.StatusBadRequest || countUsers(t, db) != 0 {
		t.Fatalf("expected an expired link to be refused, got %d", status)
	}
}

func TestHostedSignup_IsOffOnSelfHostedServers(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)

	if status, _, _ := callJSON(t, srv, "POST", "/api/v1/auth/signup", `{"email":"dev@example.com"}`, nil, ""); status != http.StatusNotFound {
		t.Fatalf("expected signup to be off, got %d", status)
	}
	_, config, _ := callJSON(t, srv, "GET", "/api/v1/auth/auth-config", "", nil, "")
	if config["hosted"] != false || config["email_signup_enabled"] != false || config["is_first_signup"] != true {
		t.Fatalf("unexpected self-hosted config: %v", config)
	}
}

func TestHostedTeams_ShareNamesButNotAddresses(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv, _ := newHostedServer(t, db)
	session := CreateSessionForUser(t, db, CreateTestUser(t, db, "dev@example.com", false))

	create := func(name string) string {
		t.Helper()
		status, body, _ := callJSON(t, srv, "POST", "/api/v1/team/", fmt.Sprintf(`{"name":%q}`, name), session, "")
		if status != http.StatusOK || body["name"] != name {
			t.Fatalf("create %q: status %d, body %v", name, status, body)
		}
		return body["slug"].(string)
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
	srv, _ := newHostedServer(t, db)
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
	srv, _ := newHostedServer(t, db)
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
	srv, _ := newHostedServer(t, db)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)

	status, body, _ := callJSON(t, srv, "GET", "/api/v1/config/stats", "", CreateSessionForUser(t, db, owner), team.Slug)
	if status != http.StatusOK || body["team_stats"] == nil || body["system_stats"] != nil {
		t.Fatalf("expected only team stats: status %d, body %v", status, body)
	}
}

func TestHostedReservations_BelongToTheTeam(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv, _ := newHostedServer(t, db)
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
	_, outsiderMembership := CreateTeamAndTeamUser(t, db, "Other", outsider, models.RoleOwner)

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
