package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
)

type fakeGoogleService struct {
	state, nonce string
	account      models.ProviderAccount
}

func (f *fakeGoogleService) AuthURL(state, _, nonce string) string {
	f.state, f.nonce = state, nonce
	return "/google/oauth"
}

func (f *fakeGoogleService) Account(_ context.Context, _, _, nonce string) (models.ProviderAccount, error) {
	if nonce == "" || nonce != f.nonce {
		return models.ProviderAccount{}, errors.New("wrong nonce")
	}
	return f.account, nil
}

type identityTest struct {
	*codeTest
	github *fakeGitHubService
	google *fakeGoogleService
}

func newIdentityTest(t *testing.T, hosted bool) *identityTest {
	db, cleanup := newAuthTestDB(t)
	t.Cleanup(cleanup)
	handler := NewHandler(db, session.New(), &serverConfig.AdminConfig{
		Hosted: hosted, Debug: true, ClientIPHeader: "X-Test-IP", GithubClientID: "id", GithubSecret: "secret",
	})
	mailer, github, google := &fakeMailer{sent: make(chan string, 5)}, &fakeGitHubService{}, &fakeGoogleService{}
	handler.mailer, handler.githubService, handler.googleService = mailer, github, google
	app := fiber.New()
	app.Get("/code", handler.GetCode)
	app.Post("/code", handler.SendCode)
	app.Post("/code/verify", handler.VerifyCode)
	app.Get("/github", handler.GitHubLogin)
	app.Get("/github/callback", handler.GitHubCallback)
	app.Get("/google", handler.GoogleLogin)
	app.Get("/google/callback", handler.GoogleCallback)
	return &identityTest{codeTest: &codeTest{t: t, db: db, app: app, mailer: mailer}, github: github, google: google}
}

func (b *browser) get(path string) *http.Response {
	b.t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for name, value := range b.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	resp, err := b.app.Test(req, -1)
	if err != nil {
		b.t.Fatal(err)
	}
	resp.Body.Close()
	for _, cookie := range resp.Cookies() {
		b.cookies[cookie.Name] = cookie.Value
	}
	return resp
}

// signInWithGitHub returns the page that GitHub sign-in ends on.
func (i *identityTest) signInWithGitHub(b *browser, id int64, verifiedEmail string) string {
	i.t.Helper()
	i.github.user = &services.GitHubUser{ID: id, Login: fmt.Sprintf("octocat-%d", id)}
	i.github.verifiedEmail = verifiedEmail
	delete(b.cookies, middleware.SessionCookie)
	b.get("/github")
	return b.get("/github/callback?code=ok&state=" + url.QueryEscape(i.github.state)).Header.Get("Location")
}

// signInWithGoogle returns the page that Google sign-in ends on.
func (i *identityTest) signInWithGoogle(b *browser, id, verifiedEmail string, runsMailbox bool) string {
	i.t.Helper()
	i.google.account = models.ProviderAccount{Provider: models.ProviderGoogle, ID: id, Email: verifiedEmail, RunsMailbox: runsMailbox}
	delete(b.cookies, middleware.SessionCookie)
	b.get("/google")
	return b.get("/google/callback?code=ok&state=" + url.QueryEscape(i.google.state)).Header.Get("Location")
}

// signedInAs returns the email of the person signed in, or nothing.
func (b *browser) signedInAs() string {
	var session models.Session
	b.db.Preload("User").Where("token = ?", b.cookies[middleware.SessionCookie]).First(&session)
	return session.User.Email
}

func (i *identityTest) addUser(email string, githubIDs ...int64) *models.User {
	i.t.Helper()
	user := &models.User{Email: email}
	if err := i.db.Create(user).Error; err != nil {
		i.t.Fatal(err)
	}
	for _, id := range githubIDs {
		account := models.ProviderAccount{Provider: models.ProviderGitHub, ID: fmt.Sprint(id)}
		if err := i.db.Create(models.NewUserIdentity(user.ID, account)).Error; err != nil {
			i.t.Fatal(err)
		}
	}
	return user
}

func (i *identityTest) connectedIDs(user *models.User) []string {
	ids := []string{}
	i.db.Model(&models.UserIdentity{}).Where("user_id = ?", user.ID).Order("id").Pluck("provider_user_id", &ids)
	return ids
}

// The tests below are the rows of the account rules in the feature specs.

func TestAccounts_ConnectedAccountSignsInAfterItsEmailChanged(t *testing.T) {
	i := newIdentityTest(t, true)
	i.addUser("dev@example.com", 7)
	i.addUser("new-address@example.com")
	b := i.browser("192.0.2.1")
	if page := i.signInWithGitHub(b, 7, "new-address@example.com"); page != "/new-team" || b.signedInAs() != "dev@example.com" {
		t.Fatalf("landed on %s as %q", page, b.signedInAs())
	}
}

func TestAccounts_NewVerifiedEmailCreatesAnAccount(t *testing.T) {
	i := newIdentityTest(t, true)
	b := i.browser("192.0.2.1")
	if page := i.signInWithGitHub(b, 7, "Dev@Example.com"); page != "/new-team" || b.signedInAs() != "dev@example.com" {
		t.Fatalf("landed on %s as %q", page, b.signedInAs())
	}
	var identity models.UserIdentity
	i.db.First(&identity)
	if identity.ProviderUserID != "7" || identity.Email != "dev@example.com" || identity.Name != "octocat-7" {
		t.Fatalf("unexpected identity %+v", identity)
	}
}

func TestAccounts_ExistingEmailNeedsACode(t *testing.T) {
	i := newIdentityTest(t, true)
	user := i.addUser("dev@example.com")
	b := i.browser("192.0.2.1")

	if page := i.signInWithGitHub(b, 7, "dev@example.com"); page != "/link-account" || b.signedInAs() != "" || len(i.connectedIDs(user)) != 0 {
		t.Fatalf("an address alone opened the account: %s %q", page, b.signedInAs())
	}
	if status, body := b.verify("123456"); status != http.StatusBadRequest || body["code"] != "code_expired" {
		t.Fatalf("no code was sent yet: %d %v", status, body)
	}
	if status, body := b.post("/code", `{"connect":true}`); status != http.StatusOK || body["email"] != "dev@example.com" || i.mailer.to != "dev@example.com" {
		t.Fatalf("send: %d %v", status, body)
	}
	b.expect(otherCode(i.mailer.code()), http.StatusBadRequest, "code_wrong")
	if len(i.connectedIDs(user)) != 0 {
		t.Fatal("a wrong code connected GitHub")
	}
	b.expect(i.mailer.code(), http.StatusOK, "")
	if b.signedInAs() != "dev@example.com" || len(i.connectedIDs(user)) != 1 || i.users() != 1 {
		t.Fatalf("signed in as %q with %v", b.signedInAs(), i.connectedIDs(user))
	}

	// From now on GitHub is enough.
	if page := i.signInWithGitHub(b, 7, "dev@example.com"); page != "/new-team" || b.signedInAs() != "dev@example.com" {
		t.Fatalf("second sign-in landed on %s", page)
	}
}

func TestAccounts_OutdatedEmailCannotOpenTheAccount(t *testing.T) {
	i := newIdentityTest(t, true)
	user := i.addUser("shared@example.com")
	// A former owner of the address still has it on GitHub, but only has their
	// own mailbox now.
	former := i.browser("203.0.113.1")
	i.signInWithGitHub(former, 13, "shared@example.com")
	if status, _ := former.post("/code", `{"connect":true,"email":"former@example.com"}`); status != http.StatusOK {
		t.Fatalf("send: %d", status)
	}
	former.expect(i.mailer.code(), http.StatusOK, "")
	if former.signedInAs() != "former@example.com" || len(i.connectedIDs(user)) != 0 {
		t.Fatalf("signed in as %q, victim has %v", former.signedInAs(), i.connectedIDs(user))
	}
}

func TestAccounts_NoVerifiedEmailAsksForOne(t *testing.T) {
	for _, existing := range []bool{true, false} {
		t.Run(fmt.Sprintf("existing account %v", existing), func(t *testing.T) {
			i := newIdentityTest(t, true)
			if existing {
				i.addUser("dev@example.com")
			}
			b := i.browser("192.0.2.1")
			if page := i.signInWithGitHub(b, 7, ""); page != "/link-account" || b.signedInAs() != "" {
				t.Fatalf("landed on %s as %q", page, b.signedInAs())
			}
			if status, body := b.post("/code", `{"connect":true}`); status != http.StatusBadRequest || body["code"] != "invalid_email" {
				t.Fatalf("no address: %d %v", status, body)
			}
			if status, body := b.post("/code", `{"connect":true,"email":"dev@example.com"}`); status != http.StatusOK {
				t.Fatalf("send: %d %v", status, body)
			}
			b.expect(i.mailer.code(), http.StatusOK, "")
			i.signInWithGitHub(b, 7, "")
			if b.signedInAs() != "dev@example.com" || i.users() != 1 {
				t.Fatalf("existing = %v: signed in as %q", existing, b.signedInAs())
			}
		})
	}
}

func TestAccounts_CodeSignsInToTheAccountGitHubMade(t *testing.T) {
	i := newIdentityTest(t, true)
	b := i.browser("192.0.2.1")
	i.signInWithGitHub(b, 7, "dev@example.com")
	other := i.browser("192.0.2.2")
	other.expect(other.mustSend("dev@example.com"), http.StatusOK, "")
	if other.signedInAs() != "dev@example.com" || i.users() != 1 {
		t.Fatalf("signed in as %q with %d accounts", other.signedInAs(), i.users())
	}
}

func TestAccounts_RefusesASecondGitHubAccount(t *testing.T) {
	i := newIdentityTest(t, true)
	user := i.addUser("dev@example.com", 7)
	b := i.browser("192.0.2.1")
	if page := i.signInWithGitHub(b, 8, "dev@example.com"); page != "/?code=other-account-connected" || b.signedInAs() != "" {
		t.Fatalf("landed on %s as %q", page, b.signedInAs())
	}

	// The same through an address typed on the connect page.
	i.signInWithGitHub(b, 8, "")
	b.post("/code", `{"connect":true,"email":"dev@example.com"}`)
	b.expect(i.mailer.code(), http.StatusConflict, "other_account_connected")
	if ids := i.connectedIDs(user); b.signedInAs() != "" || len(ids) != 1 || ids[0] != "7" {
		t.Fatalf("signed in as %q with %v", b.signedInAs(), ids)
	}
}

func TestAccounts_OrdinaryCodeDoesNotConnectAWaitingAccount(t *testing.T) {
	i := newIdentityTest(t, true)
	user := i.addUser("dev@example.com")
	b := i.browser("192.0.2.1")
	i.signInWithGitHub(b, 7, "dev@example.com")
	b.expect(b.mustSend("dev@example.com"), http.StatusOK, "")
	if len(i.connectedIDs(user)) != 0 {
		t.Fatal("GitHub was connected without asking")
	}
	if status, body := i.browser("192.0.2.9").post("/code", `{"connect":true}`); status != http.StatusBadRequest || body["code"] != "code_expired" {
		t.Fatalf("nothing to connect: %d %v", status, body)
	}
}

func TestAccounts_ResendingKeepsTheWaitingAccount(t *testing.T) {
	i := newIdentityTest(t, true)
	user := i.addUser("dev@example.com")
	b := i.browser("192.0.2.1")
	i.signInWithGitHub(b, 7, "dev@example.com")
	for range 2 {
		if status, body := b.post("/code", `{"connect":true}`); status != http.StatusOK {
			t.Fatalf("send: %d %v", status, body)
		}
	}
	if b.get("/code").StatusCode != http.StatusOK || i.browser("192.0.2.9").get("/code").StatusCode != http.StatusNotFound {
		t.Fatal("only the browser that asked may see what it is waiting for")
	}
	b.expect(i.mailer.code(), http.StatusOK, "")
	if len(i.connectedIDs(user)) != 1 {
		t.Fatal("GitHub was not connected")
	}
}

func TestAccounts_SelfHostedStillConnectsByVerifiedEmail(t *testing.T) {
	i := newIdentityTest(t, false)
	user := i.addUser("dev@example.com", 7)
	b := i.browser("192.0.2.1")
	i.signInWithGitHub(b, 8, "dev@example.com")
	if ids := i.connectedIDs(user); b.signedInAs() != "dev@example.com" || len(ids) != 1 || ids[0] != "8" {
		t.Fatalf("signed in as %q with %v", b.signedInAs(), ids)
	}
	if page := i.signInWithGitHub(b, 9, ""); page != "/?code=private-email" {
		t.Fatalf("landed on %s", page)
	}
}

func TestGitHubLogin_StateWorksOnceAndNextIsKept(t *testing.T) {
	i := newIdentityTest(t, true)
	i.addUser("dev@example.com", 7)
	i.github.user = &services.GitHubUser{ID: 7}
	b := i.browser("192.0.2.1")
	b.get("/github?next=" + url.QueryEscape("/acme/users"))
	session := b.cookies["session_id"]
	callback := "/github/callback?code=ok&state=" + url.QueryEscape(i.github.state)
	if page := b.get(callback).Header.Get("Location"); page != "/acme/users" {
		t.Fatalf("landed on %s", page)
	}
	if i.github.verifier == "" || i.github.exchangedVerifier != i.github.verifier {
		t.Fatal("the code has to be exchanged with the verifier of this sign-in")
	}
	b.cookies["session_id"] = session
	if page := b.get(callback).Header.Get("Location"); page != "/?code=invalid-state" {
		t.Fatalf("the state was used twice: %s", page)
	}

	// The connect page also gets the page to return to.
	i.addUser("other@example.com")
	i.github.user, i.github.verifiedEmail = &services.GitHubUser{ID: 9}, "other@example.com"
	b.get("/github?next=" + url.QueryEscape("/acme/users"))
	if page := b.get("/github/callback?code=ok&state=" + url.QueryEscape(i.github.state)).Header.Get("Location"); page != "/link-account?next=%2Facme%2Fusers" {
		t.Fatalf("landed on %s", page)
	}
}

func TestAccounts_GoogleConnectsTheMailboxesItRuns(t *testing.T) {
	i := newIdentityTest(t, true)
	user := i.addUser("dev@gmail.com", 7)
	b := i.browser("192.0.2.1")
	if page := i.signInWithGoogle(b, "g1", "dev@gmail.com", true); page != "/new-team" || b.signedInAs() != "dev@gmail.com" {
		t.Fatalf("landed on %s as %q", page, b.signedInAs())
	}
	if ids := i.connectedIDs(user); len(ids) != 2 {
		t.Fatalf("connected accounts: %v", ids)
	}
	select {
	case notice := <-i.mailer.sent:
		if notice != "dev@gmail.com" {
			t.Fatalf("notice went to %s", notice)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no notice about the new way to sign in")
	}
}

func TestAccounts_GoogleNeedsACodeForOtherMailboxes(t *testing.T) {
	i := newIdentityTest(t, true)
	user := i.addUser("dev@example.com")
	b := i.browser("192.0.2.1")
	if page := i.signInWithGoogle(b, "g1", "dev@example.com", false); page != "/link-account" || b.signedInAs() != "" || len(i.connectedIDs(user)) != 0 {
		t.Fatalf("landed on %s as %q", page, b.signedInAs())
	}
	b.post("/code", `{"connect":true}`)
	b.expect(i.mailer.code(), http.StatusOK, "")
	if b.signedInAs() != "dev@example.com" || len(i.connectedIDs(user)) != 1 {
		t.Fatalf("signed in as %q with %v", b.signedInAs(), i.connectedIDs(user))
	}
}

func TestAccounts_GitHubGoogleAndACodeReachOneAccount(t *testing.T) {
	i := newIdentityTest(t, true)
	b := i.browser("192.0.2.1")
	i.signInWithGitHub(b, 7, "dev@gmail.com")
	i.signInWithGoogle(b, "g1", "dev@gmail.com", true)
	if b.signedInAs() != "dev@gmail.com" {
		t.Fatalf("Google signed in as %q", b.signedInAs())
	}
	<-i.mailer.sent
	b.expect(b.mustSend("dev@gmail.com"), http.StatusOK, "")
	if b.signedInAs() != "dev@gmail.com" || i.users() != 1 {
		t.Fatalf("signed in as %q with %d accounts", b.signedInAs(), i.users())
	}
}

func TestAccounts_RefusesASecondGoogleAccount(t *testing.T) {
	i := newIdentityTest(t, true)
	b := i.browser("192.0.2.1")
	i.signInWithGoogle(b, "g1", "dev@example.com", true)
	if page := i.signInWithGoogle(b, "g2", "dev@example.com", true); page != "/?code=other-account-connected" || b.signedInAs() != "" {
		t.Fatalf("landed on %s as %q", page, b.signedInAs())
	}
}

func TestAccounts_SelfHostedGoogleOnlyTrustsMailboxesItRuns(t *testing.T) {
	i := newIdentityTest(t, false)
	i.addUser("dev@example.com")
	b := i.browser("192.0.2.1")
	if page := i.signInWithGoogle(b, "g1", "dev@example.com", false); page != "/?code=google-email-not-accepted" || b.signedInAs() != "" {
		t.Fatalf("landed on %s as %q", page, b.signedInAs())
	}
	i.signInWithGoogle(b, "g1", "dev@example.com", true)
	if b.signedInAs() != "dev@example.com" {
		t.Fatalf("signed in as %q", b.signedInAs())
	}
	// People without an account still need auto signup.
	if page := i.signInWithGoogle(b, "g2", "stranger@gmail.com", true); page != "/?code=auto-signup-disabled" || i.users() != 1 {
		t.Fatalf("landed on %s", page)
	}
}

func TestOAuth_AnswerOfOneProviderDoesNotFinishAnother(t *testing.T) {
	i := newIdentityTest(t, true)
	i.google.account = models.ProviderAccount{Provider: models.ProviderGoogle, ID: "g1", Email: "dev@gmail.com", RunsMailbox: true}
	b := i.browser("192.0.2.1")
	b.get("/github")
	if page := b.get("/google/callback?code=ok&state=" + url.QueryEscape(i.github.state)).Header.Get("Location"); page != "/?code=invalid-state" {
		t.Fatalf("landed on %s", page)
	}
	b.get("/google")
	if page := b.get("/google/callback?error=access_denied&state=" + url.QueryEscape(i.google.state)).Header.Get("Location"); page != "/?code=google-cancelled" {
		t.Fatalf("landed on %s", page)
	}
}
