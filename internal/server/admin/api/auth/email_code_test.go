package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

var codeInEmail = regexp.MustCompile(`(?m)^\d{6}$`)

type fakeMailer struct {
	to, body string
	err      error
	sent     chan string // addresses that got something other than a code
}

func (m *fakeMailer) Send(_ context.Context, to, _, body string) error {
	if !codeInEmail.MatchString(body) {
		m.sent <- to
		return nil
	}
	m.to, m.body = to, body
	return m.err
}

func (m *fakeMailer) code() string {
	return codeInEmail.FindString(m.body)
}

type codeTest struct {
	t      *testing.T
	db     *gorm.DB
	app    *fiber.App
	mailer *fakeMailer
}

func newCodeTest(t *testing.T) *codeTest {
	db, cleanup := newAuthTestDB(t)
	t.Cleanup(cleanup)
	handler := NewHandler(db, nil, &serverConfig.AdminConfig{Hosted: true, Debug: true, ClientIPHeader: "X-Test-IP"})
	mailer := &fakeMailer{sent: make(chan string, 5)}
	handler.mailer = mailer
	app := fiber.New()
	app.Post("/code", handler.SendCode)
	app.Post("/code/verify", handler.VerifyCode)
	return &codeTest{t: t, db: db, app: app, mailer: mailer}
}

// browser keeps cookies the way a real one does.
type browser struct {
	*codeTest
	ip      string
	cookies map[string]string
}

func (c *codeTest) browser(ip string) *browser {
	return &browser{codeTest: c, ip: ip, cookies: map[string]string{}}
}

func (b *browser) post(path, body string) (int, map[string]any) {
	b.t.Helper()
	return b.call(http.MethodPost, path, body)
}

func (b *browser) call(method, path, body string) (int, map[string]any) {
	b.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-IP", b.ip)
	for name, value := range b.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	resp, err := b.app.Test(req, -1)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	for _, cookie := range resp.Cookies() {
		b.cookies[cookie.Name] = cookie.Value
	}
	var decoded map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&decoded)
	return resp.StatusCode, decoded
}

// send asks for a code, after GitHub sign-in if nothing is waiting yet.
func (b *browser) send(email string) (int, map[string]any) {
	b.t.Helper()
	codes := services.NewLoginCodeService(b.db)
	if _, err := codes.Find(context.Background(), b.cookies["__Host-portr_login"]); err != nil {
		attempt, err := codes.BeginConnect(context.Background(), models.ProviderAccount{
			Provider: models.ProviderGitHub, ID: "of " + models.NormalizeEmail(email),
		})
		if err != nil {
			b.t.Fatal(err)
		}
		b.cookies["__Host-portr_login"] = attempt
	}
	return b.post("/code", fmt.Sprintf(`{"email":%q}`, email))
}

func (b *browser) verify(code string) (int, map[string]any) {
	b.t.Helper()
	return b.post("/code/verify", fmt.Sprintf(`{"code":%q}`, code))
}

func (b *browser) mustSend(email string) string {
	b.t.Helper()
	if status, body := b.send(email); status != http.StatusOK {
		b.t.Fatalf("send: %d %v", status, body)
	}
	return b.mailer.code()
}

func (b *browser) expect(code string, wantStatus int, wantCode string) {
	b.t.Helper()
	if status, body := b.verify(code); status != wantStatus || (wantCode != "" && body["code"] != wantCode) {
		b.t.Fatalf("verify: got %d %v, want %d %s", status, body, wantStatus, wantCode)
	}
}

func otherCode(code string) string {
	if code == "000000" {
		return "000001"
	}
	return "000000"
}

func (c *codeTest) users() int64 {
	var count int64
	c.db.Model(&models.User{}).Count(&count)
	return count
}

func TestEmailCode_CreatesOneAccountAndSignsIn(t *testing.T) {
	c := newCodeTest(t)
	first := c.browser("192.0.2.1")

	code := first.mustSend(" Dev@Example.com ")
	if c.mailer.to != "dev@example.com" || c.users() != 0 {
		t.Fatalf("sent to %q with %d users, want no account before the code is entered", c.mailer.to, c.users())
	}
	var stored models.LoginCode
	c.db.First(&stored)
	if strings.Contains(fmt.Sprintf("%+v", stored), code) || strings.Contains(fmt.Sprintf("%+v", stored), first.cookies["__Host-portr_login"]) {
		t.Fatal("the code and the browser's secret must not be stored as they are")
	}

	status, body := first.verify(code[:3] + " " + code[3:])
	if status != http.StatusOK || body["redirect_to"] != "/new-team" {
		t.Fatalf("verify: %d %v", status, body)
	}
	var session models.Session
	if err := c.db.Preload("User").Where("token = ?", first.cookies[middleware.SessionCookie]).First(&session).Error; err != nil {
		t.Fatalf("no session: %v", err)
	}
	if session.User.Email != "dev@example.com" || session.User.IsSuperuser || first.cookies["__Host-portr_login"] != "" {
		t.Fatalf("unexpected result: %+v, cookies %v", session.User, first.cookies)
	}

	second := c.browser("192.0.2.2")
	second.expect(second.mustSend("DEV@example.com"), http.StatusOK, "")
	if c.users() != 1 {
		t.Fatalf("got %d accounts for one address", c.users())
	}
}

func TestEmailCode_ReturnsToTheRequestedPage(t *testing.T) {
	c := newCodeTest(t)
	b := c.browser("192.0.2.1")
	for next, want := range map[string]string{"/acme/users": "/acme/users", "https://example.invalid": "/new-team", `/\\example.invalid`: "/new-team"} {
		code := b.mustSend("dev@example.com")
		if status, body := b.post("/code/verify", fmt.Sprintf(`{"code":%q,"next":"%s"}`, code, next)); status != http.StatusOK || body["redirect_to"] != want {
			t.Errorf("next %s: got %d %v", next, status, body)
		}
	}
}

func TestEmailCode_RefusesUsedReplacedAndExpiredCodes(t *testing.T) {
	c := newCodeTest(t)
	b := c.browser("192.0.2.1")

	code := b.mustSend("used@example.com")
	attempt := b.cookies["__Host-portr_login"]
	b.expect(code, http.StatusOK, "")
	b.cookies["__Host-portr_login"] = attempt
	b.expect(code, http.StatusBadRequest, "code_expired")

	code = b.mustSend("replaced@example.com")
	attempt = b.cookies["__Host-portr_login"]
	b.mustSend("replaced@example.com")
	b.cookies["__Host-portr_login"] = attempt
	b.expect(code, http.StatusBadRequest, "code_expired")

	code = b.mustSend("expired@example.com")
	c.db.Model(&models.LoginCode{}).Where("email = ?", "expired@example.com").Update("expires_at", time.Now().UTC().Add(-time.Second))
	b.expect(code, http.StatusBadRequest, "code_expired")

	if c.users() != 1 {
		t.Fatalf("a refused code created an account: %d", c.users())
	}
}

func TestEmailCode_AllowsFiveTries(t *testing.T) {
	c := newCodeTest(t)
	b := c.browser("192.0.2.1")

	code := b.mustSend("dev@example.com")
	for range 4 {
		b.expect(otherCode(code), http.StatusBadRequest, "code_wrong")
	}
	b.expect(code, http.StatusOK, "")

	code = b.mustSend("dev@example.com")
	for range 4 {
		b.expect(otherCode(code), http.StatusBadRequest, "code_wrong")
	}
	b.expect(otherCode(code), http.StatusBadRequest, "code_expired")
	b.expect(code, http.StatusBadRequest, "code_expired")
}

func TestEmailCode_OnlyWorksInTheBrowserThatAsked(t *testing.T) {
	c := newCodeTest(t)
	victim, stranger := c.browser("192.0.2.1"), c.browser("203.0.113.1")

	victimCode := victim.mustSend("victim@example.com")
	strangerCode := stranger.mustSend("stranger@example.com")
	if victimCode != strangerCode {
		stranger.expect(victimCode, http.StatusBadRequest, "code_wrong")
	}
	c.browser("203.0.113.2").expect(victimCode, http.StatusBadRequest, "code_expired")

	// Neither the guesses nor a stranger asking for a code for the same
	// address touch the victim's own code.
	c.browser("203.0.113.3").mustSend("victim@example.com")
	var waiting models.LoginCode
	c.db.Where("email = ?", "victim@example.com").First(&waiting)
	if waiting.Tries != 0 {
		t.Fatalf("a stranger used up %d tries", waiting.Tries)
	}
	victim.expect(victimCode, http.StatusOK, "")
}

func TestEmailCode_ParallelRequestsUseItOnce(t *testing.T) {
	c := newCodeTest(t)
	attempt, code, err := services.NewLoginCodeService(c.db).Create(context.Background(), "dev@example.com", "", models.ProviderAccount{})
	if err != nil {
		t.Fatal(err)
	}
	var signedIn sync.Map
	var wg sync.WaitGroup
	for i := range 5 {
		wg.Go(func() {
			if _, err := services.NewLoginCodeService(c.db).SignIn(context.Background(), attempt, code); err == nil {
				signedIn.Store(i, true)
			}
		})
	}
	wg.Wait()
	count := 0
	signedIn.Range(func(_, _ any) bool { count++; return true })
	if count > 1 {
		t.Fatalf("one code signed in %d times", count)
	}
}

func TestEmailCode_LimitsSendingAndGuessing(t *testing.T) {
	c := newCodeTest(t)
	b := c.browser("192.0.2.1")
	for range 5 {
		b.mustSend("dev@example.com")
	}
	if status, body := b.send("dev@example.com"); status != http.StatusTooManyRequests || body["code"] != "rate_limited" {
		t.Fatalf("sixth code: %d %v", status, body)
	}
	b.mustSend("other@example.com")

	// Wrong codes add up over new codes.
	guesser := c.browser("198.51.100.1")
	for range 5 {
		wrong := otherCode(guesser.mustSend("target@example.com"))
		for range 5 {
			if status, _ := guesser.verify(wrong); status != http.StatusBadRequest {
				t.Fatalf("guess: %d", status)
			}
		}
	}
	// They do not count against the owner of the address on another network.
	owner := c.browser("192.0.2.7")
	owner.expect(owner.mustSend("target@example.com"), http.StatusOK, "")

	// Guesses from many networks run into a limit too.
	limit := newCodeLimit()
	for i := range 100 {
		if _, ok := limit.allowTry(fmt.Sprintf("network %d", i), "target@example.com"); !ok {
			t.Fatalf("try %d was refused", i)
		}
	}
	if _, ok := limit.allowTry("one more network", "target@example.com"); ok {
		t.Error("guesses from many networks are not limited")
	}
}

func TestEmailCode_LimitsGuessingFromOneNetwork(t *testing.T) {
	limit := newCodeLimit()
	for range 25 {
		if _, ok := limit.allowTry("network", "target@example.com"); !ok {
			t.Fatal("refused too early")
		}
	}
	if _, ok := limit.allowTry("network", "target@example.com"); ok {
		t.Error("guesses are not limited")
	}
	limit.returnTry("network", "target@example.com")
	if _, ok := limit.allowTry("network", "target@example.com"); !ok {
		t.Error("a right code must not count")
	}
}

func TestEmailCode_RefusesBadInputAndFailedMail(t *testing.T) {
	c := newCodeTest(t)
	b := c.browser("192.0.2.1")
	for _, email := range []string{"", "dev", "dev@example", "a@example.com\r\nBcc: b@example.com", strings.Repeat("a", 250) + "@example.com"} {
		if status, body := b.send(email); status != http.StatusBadRequest || body["code"] != "invalid_email" {
			t.Errorf("%q: %d %v", email, status, body)
		}
	}
	for _, code := range []string{"", "12345", "1234567", "abcdef"} {
		b.expect(code, http.StatusBadRequest, "code_wrong")
	}

	c.mailer.err = errors.New("mail server is down")
	if status, body := b.send("dev@example.com"); status != http.StatusBadGateway || body["code"] != "email_not_sent" {
		t.Fatalf("failed mail: %d %v", status, body)
	}
	var codes int64
	c.db.Model(&models.LoginCode{}).Where("code_hash <> ''").Count(&codes)
	if codes != 0 {
		t.Fatal("a code that was never sent must not stay")
	}
	c.mailer.err = nil
	if status, body := b.post("/code", `{"email":"dev@example.com"}`); status != http.StatusOK {
		t.Fatalf("the account no longer waits: %d %v", status, body)
	}
	b.expect(c.mailer.code(), http.StatusOK, "")
}

func TestEmailCode_IsNotAWayToSignInByItself(t *testing.T) {
	c := newCodeTest(t)
	if err := c.db.Create(&models.User{Email: "dev@example.com"}).Error; err != nil {
		t.Fatal(err)
	}
	b := c.browser("192.0.2.1")
	if status, body := b.post("/code", `{"email":"dev@example.com"}`); status != http.StatusBadRequest || body["code"] != "code_expired" || c.mailer.to != "" {
		t.Fatalf("got %d %v, sent to %q", status, body, c.mailer.to)
	}
}
