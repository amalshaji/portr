package server_test

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	serverAdmin "github.com/amalshaji/portr/internal/server/admin"
	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"gorm.io/gorm"
)

const invitesPath = "/api/v1/team/invites"

var inviteLink = regexp.MustCompile(`http://localhost:8000/invite#token=([A-Z2-7]{26})`)

type inviteTest struct {
	t     *testing.T
	db    *gorm.DB
	srv   *serverAdmin.Server
	mail  chan string
	stop  func()
	team  *models.Team
	owner *models.Session
}

func newInviteTest(t *testing.T) *inviteTest {
	t.Helper()
	db, cleanup := NewTestDB(t)
	t.Cleanup(cleanup)
	port, mail, stop := startMailServer(t)
	srv := NewTestServerWithConfig(t, db, func(cfg *serverConfig.AdminConfig) {
		cfg.Hosted = true
		cfg.Transport = serverConfig.TransportWebSocket
		cfg.SMTP = serverConfig.SMTPConfig{Host: "127.0.0.1", Port: port, From: "hello@example.com"}
	})
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	return &inviteTest{t: t, db: db, srv: srv, mail: mail, stop: stop, team: team, owner: CreateSessionForUser(t, db, owner)}
}

func startMailServer(t *testing.T) (int, chan string, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stop := func() { listener.Close() }
	t.Cleanup(stop)
	mail := make(chan string, 100)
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
					switch strings.ToUpper(line) {
					case "DATA":
						_ = text.PrintfLine("354 go")
						body, err := text.ReadDotBytes()
						if err != nil {
							return
						}
						mail <- string(body)
						_ = text.PrintfLine("250 ok")
					case "QUIT":
						_ = text.PrintfLine("221 bye")
						return
					default:
						_ = text.PrintfLine("250 ok")
					}
				}
			}()
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, mail, stop
}

func (i *inviteTest) call(method, path, body string, session *models.Session, want int) map[string]any {
	i.t.Helper()
	status, response, _ := callJSON(i.t, i.srv, method, path, body, session, i.team.Slug)
	if status != want {
		i.t.Fatalf("%s %s %s: status %d, want %d, body %v", method, path, body, status, want, response)
	}
	return response
}

func (i *inviteTest) token() string {
	i.t.Helper()
	select {
	case message := <-i.mail:
		link := inviteLink.FindStringSubmatch(message)
		if link == nil {
			i.t.Fatalf("no link in the email:\n%s", message)
		}
		return link[1]
	case <-time.After(5 * time.Second):
		i.t.Fatal("no email arrived")
		return ""
	}
}

func (i *inviteTest) invite(email, role string) (path, token string) {
	i.t.Helper()
	body := i.call("POST", invitesPath, fmt.Sprintf(`{"email":%q,"role":%q}`, email, role), i.owner, http.StatusCreated)
	return fmt.Sprintf("%s/%v", invitesPath, body["id"]), i.token()
}

func (i *inviteTest) signIn(email string) *models.Session {
	i.t.Helper()
	return CreateSessionForUser(i.t, i.db, CreateTestUser(i.t, i.db, email, false))
}

func (i *inviteTest) accept(token string, session *models.Session, want int) map[string]any {
	i.t.Helper()
	return i.call("POST", "/api/v1/invite/accept", fmt.Sprintf(`{"token":%q}`, token), session, want)
}

func (i *inviteTest) role(email string) string {
	i.t.Helper()
	var roles []string
	if err := i.db.Model(&models.TeamUser{}).Joins(`JOIN "user" ON "user".id = team_users.user_id`).
		Where(`team_users.team_id = ? AND "user".email = ?`, i.team.ID, email).Pluck("role", &roles).Error; err != nil {
		i.t.Fatal(err)
	}
	return strings.Join(roles, ",")
}

func TestInvite_IsAcceptedOnceByTheInvitedAddress(t *testing.T) {
	i := newInviteTest(t)
	_, token := i.invite(" New@Example.com ", models.RoleAdmin)

	shown := i.call("POST", "/api/v1/invite", fmt.Sprintf(`{"token":%q}`, token), nil, http.StatusOK)
	if shown["team_name"] != "Acme" || shown["email"] != "new@example.com" || shown["role"] != models.RoleAdmin ||
		shown["invited_by"] != "owner@example.com" || shown["signed_in_as"] != nil {
		t.Errorf("unexpected invite: %v", shown)
	}

	i.accept(token, nil, http.StatusUnauthorized)
	other := i.signIn("other@example.com")
	if body := i.accept(token, other, http.StatusForbidden); body["code"] != "wrong_account" {
		t.Errorf("unexpected refusal: %v", body)
	}
	if shown := i.call("POST", "/api/v1/invite", fmt.Sprintf(`{"token":%q}`, token), other, http.StatusOK); shown["signed_in_as"] != "other@example.com" {
		t.Errorf("expected the page to know who is signed in: %v", shown)
	}
	if role := i.role("other@example.com"); role != "" {
		t.Fatalf("another address joined as %q", role)
	}

	invited := i.signIn("new@example.com")
	if body := i.accept(token, invited, http.StatusOK); body["redirect_to"] != "/acme/overview" {
		t.Errorf("unexpected answer: %v", body)
	}
	if role := i.role("new@example.com"); role != models.RoleAdmin {
		t.Errorf("joined as %q", role)
	}
	i.accept(token, invited, http.StatusNotFound)
	if list := i.call("GET", invitesPath, "", i.owner, http.StatusOK); list["count"] != float64(0) {
		t.Errorf("expected no open invites: %v", list)
	}
}

func TestInvite_ParallelAcceptsJoinOnce(t *testing.T) {
	i := newInviteTest(t)
	useOneConnection(t, i.db)
	_, token := i.invite("new@example.com", models.RoleMember)
	session := i.signIn("new@example.com")

	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			callJSON(t, i.srv, "POST", "/api/v1/invite/accept", fmt.Sprintf(`{"token":%q}`, token), session, "")
		}()
	}
	wg.Wait()
	if role := i.role("new@example.com"); role != models.RoleMember {
		t.Errorf("expected one membership, got %q", role)
	}
}

func TestInvite_ResendReplacesTheLink(t *testing.T) {
	i := newInviteTest(t)
	path, first := i.invite("new@example.com", models.RoleMember)
	if err := i.db.Model(&models.TeamInvite{}).Where("1 = 1").Update("expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	session := i.signIn("new@example.com")
	i.accept(first, session, http.StatusNotFound)
	list := i.call("GET", invitesPath, "", i.owner, http.StatusOK)
	if item := list["data"].([]any)[0].(map[string]any); item["expired"] != true {
		t.Errorf("expected an expired invite: %v", item)
	}

	if body := i.call("POST", path+"/resend", "", i.owner, http.StatusOK); body["expired"] != false {
		t.Errorf("expected a fresh invite: %v", body)
	}
	second := i.token()
	i.accept(first, session, http.StatusNotFound)
	i.accept(second, session, http.StatusOK)
}

func TestInvite_AnExpiredInviteCanBeSentAnew(t *testing.T) {
	i := newInviteTest(t)
	i.invite("new@example.com", models.RoleMember)
	i.call("POST", invitesPath, `{"email":"new@example.com","role":"admin"}`, i.owner, http.StatusConflict)
	if err := i.db.Model(&models.TeamInvite{}).Where("1 = 1").Update("expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	_, token := i.invite("new@example.com", models.RoleAdmin)
	i.accept(token, i.signIn("new@example.com"), http.StatusOK)
	if role := i.role("new@example.com"); role != models.RoleAdmin {
		t.Errorf("joined as %q", role)
	}
}

func TestInvite_CancelStopsTheLink(t *testing.T) {
	i := newInviteTest(t)
	path, token := i.invite("new@example.com", models.RoleMember)
	i.call("DELETE", path, "", i.owner, http.StatusNoContent)
	i.accept(token, i.signIn("new@example.com"), http.StatusNotFound)
	i.call("DELETE", path, "", i.owner, http.StatusNotFound)
	i.call("POST", path+"/resend", "", i.owner, http.StatusNotFound)
}

func TestInvite_OnlyForTeamManagers(t *testing.T) {
	i := newInviteTest(t)
	path, _ := i.invite("new@example.com", models.RoleMember)
	member := CreateTestUser(t, i.db, "member@example.com", false)
	createTeamMembership(t, i.db, member, i.team, models.RoleMember)
	memberSession := CreateSessionForUser(t, i.db, member)
	for _, request := range [][2]string{{"GET", invitesPath}, {"POST", invitesPath}, {"POST", path + "/resend"}, {"DELETE", path}} {
		i.call(request[0], request[1], `{"email":"x@example.com","role":"member"}`, memberSession, http.StatusForbidden)
	}

	// Owners of another team cannot reach it either.
	stranger := CreateTestUser(t, i.db, "stranger@example.com", false)
	other, _ := CreateTeamAndTeamUser(t, i.db, "Other", stranger, models.RoleOwner)
	session := CreateSessionForUser(t, i.db, stranger)
	for _, request := range [][2]string{{"POST", path + "/resend"}, {"DELETE", path}} {
		if status, _, _ := callJSON(t, i.srv, request[0], request[1], "", session, other.Slug); status != http.StatusNotFound {
			t.Errorf("%s %s: another team got %d", request[0], request[1], status)
		}
	}
}

func TestInvite_RefusesBadInput(t *testing.T) {
	i := newInviteTest(t)
	for body, want := range map[string]int{
		`{"email":"x@example.com","role":"owner"}`:                                 http.StatusBadRequest,
		`{"email":"x@example.com"}`:                                                http.StatusBadRequest,
		`{"email":"not an address","role":"member"}`:                               http.StatusBadRequest,
		`{"email":"` + strings.Repeat("a", 250) + `@example.com","role":"member"}`: http.StatusBadRequest,
		`{"email":"Owner@example.com","role":"member"}`:                            http.StatusConflict,
	} {
		i.call("POST", invitesPath, body, i.owner, want)
	}
	i.call("POST", "/api/v1/invite", `{"token":""}`, nil, http.StatusNotFound)
	i.accept("", i.owner, http.StatusNotFound)
}

func TestInvite_LimitsMailToOneAddress(t *testing.T) {
	i := newInviteTest(t)
	path, _ := i.invite("new@example.com", models.RoleMember)
	for range 4 {
		i.call("POST", path+"/resend", "", i.owner, http.StatusOK)
	}
	if body := i.call("POST", path+"/resend", "", i.owner, http.StatusTooManyRequests); body["code"] != "rate_limited" {
		t.Errorf("unexpected refusal: %v", body)
	}
}

func TestInvite_IsNotKeptWhenTheEmailFails(t *testing.T) {
	i := newInviteTest(t)
	path, token := i.invite("first@example.com", models.RoleMember)
	i.stop()
	i.call("POST", invitesPath, `{"email":"new@example.com","role":"member"}`, i.owner, http.StatusBadGateway)
	if list := i.call("GET", invitesPath, "", i.owner, http.StatusOK); list["count"] != float64(1) {
		t.Errorf("expected only the first invite: %v", list)
	}
	i.call("POST", path+"/resend", "", i.owner, http.StatusBadGateway)
	i.accept(token, i.signIn("first@example.com"), http.StatusOK)
}

func TestInvitePage_OpensSignedOutOnlyOnHostedServers(t *testing.T) {
	i := newInviteTest(t)
	open := func(srv *serverAdmin.Server) int {
		resp := DoRequest(t, srv, httptest.NewRequest("GET", "/invite", nil))
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if status := open(i.srv); status != http.StatusOK {
		t.Errorf("hosted: got %d", status)
	}
	selfHosted := NewTestServer(t, i.db)
	if status := open(selfHosted); status != http.StatusFound {
		t.Errorf("self-hosted: got %d", status)
	}
	status, _, _ := callJSON(t, selfHosted, "POST", invitesPath, `{"email":"x@example.com","role":"member"}`, i.owner, i.team.Slug)
	if status == http.StatusCreated || status == http.StatusOK {
		t.Errorf("expected no invites on a self-hosted server, got %d", status)
	}
}
