package server_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	serverAdmin "github.com/amalshaji/portr/internal/server/admin"
	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"gorm.io/gorm"
)

const (
	cliSecret = "a-secret-of-the-command-line"
	cliState  = "a-state-of-the-command-line"
)

type cliLoginTest struct {
	t       *testing.T
	db      *gorm.DB
	srv     *serverAdmin.Server
	member  *models.TeamUser
	session *models.Session
}

func newCLILoginTest(t *testing.T, hosted bool) *cliLoginTest {
	t.Helper()
	db, cleanup := NewTestDB(t)
	t.Cleanup(cleanup)
	srv := NewTestServer(t, db)
	if hosted {
		srv = newHostedServer(t, db)
	}
	user := CreateTestUser(t, db, "dev@example.com", false)
	_, member := CreateTeamAndTeamUser(t, db, "Acme", user, models.RoleMember)
	return &cliLoginTest{t: t, db: db, srv: srv, member: member, session: CreateSessionForUser(t, db, user)}
}

func cliRequest(port int, state, secret, team, extra string) string {
	sum := sha256.Sum256([]byte(secret))
	return fmt.Sprintf(`{"port":%d,"state":%q,"challenge":%q,"team":%q%s}`, port, state, hex.EncodeToString(sum[:]), team, extra)
}

func (l *cliLoginTest) authorize(body string, session *models.Session, want int) *url.URL {
	l.t.Helper()
	status, response, _ := callJSON(l.t, l.srv, "POST", "/api/v1/cli/authorize", body, session, "")
	if status != want {
		l.t.Fatalf("authorize %s: status %d, want %d, body %v", body, status, want, response)
	}
	if status != http.StatusOK {
		return nil
	}
	address, err := url.Parse(response["redirect_to"].(string))
	if err != nil || address.Scheme != "http" || address.Host != "127.0.0.1:43210" || address.Path != "/callback" || address.Query().Get("state") != cliState {
		l.t.Fatalf("unexpected address %v, error %v", response["redirect_to"], err)
	}
	return address
}

func (l *cliLoginTest) code() string {
	l.t.Helper()
	code := l.authorize(cliRequest(43210, cliState, cliSecret, "acme", ""), l.session, http.StatusOK).Query().Get("code")
	if code == "" {
		l.t.Fatal("no code")
	}
	return code
}

func (l *cliLoginTest) exchange(code, secret string) (int, map[string]any) {
	l.t.Helper()
	status, body, _ := callJSON(l.t, l.srv, "POST", "/api/v1/cli/token", fmt.Sprintf(`{"code":%q,"secret":%q}`, code, secret), nil, "")
	return status, body
}

func TestCLILogin_GivesTheKeyOnce(t *testing.T) {
	for _, hosted := range []bool{false, true} {
		t.Run(fmt.Sprintf("hosted=%v", hosted), func(t *testing.T) {
			l := newCLILoginTest(t, hosted)
			code := l.code()
			status, body := l.exchange(code, cliSecret)
			if status != http.StatusOK || body["secret_key"] != l.member.SecretKey || body["team_name"] != "Acme" {
				t.Fatalf("status %d, body %v", status, body)
			}
			if status, body := l.exchange(code, cliSecret); status != http.StatusBadRequest || body["code"] != "code_invalid" {
				t.Errorf("used code: status %d, body %v", status, body)
			}
		})
	}
}

func TestCLILogin_ParallelRequestsGetOneKey(t *testing.T) {
	l := newCLILoginTest(t, false)
	code := l.code()
	var mu sync.Mutex
	var wg sync.WaitGroup
	given := 0
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if status, _ := l.exchange(code, cliSecret); status == http.StatusOK {
				mu.Lock()
				given++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if given > 1 {
		t.Errorf("the key was given %d times", given)
	}
}

func TestCLILogin_RefusesOtherCodes(t *testing.T) {
	l := newCLILoginTest(t, false)

	code := l.code()
	if status, _ := l.exchange(code, "another-secret"); status != http.StatusBadRequest {
		t.Errorf("wrong secret: %d", status)
	}
	if status, _ := l.exchange(code, cliSecret); status != http.StatusBadRequest {
		t.Errorf("code after a wrong secret: %d", status)
	}

	code = l.code()
	if err := l.db.Model(&models.CLILoginCode{}).Where("1 = 1").Update("expires_at", time.Now().UTC().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	if status, _ := l.exchange(code, cliSecret); status != http.StatusBadRequest {
		t.Errorf("expired code: %d", status)
	}

	code = l.code()
	if err := l.db.Delete(&models.TeamUser{}, l.member.ID).Error; err != nil {
		t.Fatal(err)
	}
	if status, _ := l.exchange(code, cliSecret); status != http.StatusBadRequest {
		t.Errorf("code of a removed member: %d", status)
	}
}

func TestCLILogin_AuthorizeNeedsAMemberAndAWholeLink(t *testing.T) {
	l := newCLILoginTest(t, false)
	good := cliRequest(43210, cliState, cliSecret, "acme", "")
	l.authorize(good, nil, http.StatusUnauthorized)
	stranger := CreateSessionForUser(t, l.db, CreateTestUser(t, l.db, "other@example.com", false))
	l.authorize(good, stranger, http.StatusNotFound)
	for _, body := range []string{
		cliRequest(80, cliState, cliSecret, "acme", ""),
		cliRequest(70000, cliState, cliSecret, "acme", ""),
		cliRequest(43210, "short", cliSecret, "acme", ""),
		cliRequest(43210, cliState+"&code=x", cliSecret, "acme", ""),
		strings.Replace(good, `"challenge":"`, `"challenge":"zz`, 1),
		`{}`,
	} {
		l.authorize(body, l.session, http.StatusBadRequest)
	}
}

func TestCLILogin_CancelMakesNoCode(t *testing.T) {
	l := newCLILoginTest(t, false)
	query := l.authorize(cliRequest(43210, cliState, cliSecret, "", `,"cancel":true`), l.session, http.StatusOK).Query()
	if query.Get("error") != "cancelled" || query.Has("code") {
		t.Errorf("unexpected answer %v", query)
	}
}

func TestCLILogin_IsRateLimited(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServerWithConfig(t, db, func(cfg *serverConfig.AdminConfig) { cfg.ClientIPHeader = "X-Forwarded-For" })
	guess := func(address string) int {
		req := httptest.NewRequest("POST", "/api/v1/cli/token", strings.NewReader(`{"code":"guess","secret":"guess"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", address)
		resp := DoRequest(t, srv, req)
		defer resp.Body.Close()
		return resp.StatusCode
	}
	for range 20 {
		if status := guess("203.0.113.7"); status != http.StatusBadRequest {
			t.Fatalf("guess: %d", status)
		}
	}
	if status := guess("203.0.113.7"); status != http.StatusTooManyRequests {
		t.Errorf("one guess too many: %d", status)
	}
	if status := guess("198.51.100.7"); status != http.StatusBadRequest {
		t.Errorf("another address: %d", status)
	}
}

func TestCLILoginPage_OpensSignedOut(t *testing.T) {
	l := newCLILoginTest(t, false)
	resp := DoRequest(t, l.srv, httptest.NewRequest("GET", "/cli/login?port=43210", nil))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("got %d", resp.StatusCode)
	}
}
