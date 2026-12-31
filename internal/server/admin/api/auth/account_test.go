package auth

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
)

// signedIn returns a browser that GitHub account 7 signed in, with its user.
func (i *identityTest) signedIn(email string) (*browser, *models.User) {
	i.t.Helper()
	b := i.browser("192.0.2.1")
	i.signInWithGitHub(b, 7, email)
	var user models.User
	if err := i.db.Where("email = ?", email).First(&user).Error; err != nil {
		i.t.Fatal(err)
	}
	return b, &user
}

// connectGoogle goes through Google from the account page and returns the page
// it ends on.
func (i *identityTest) connectGoogle(b *browser, id string) string {
	i.t.Helper()
	i.google.account = models.ProviderAccount{Provider: models.ProviderGoogle, ID: id, Email: "other@example.com"}
	status, body := b.post("/me/identities/google/connect", `{"next":"/acme/my-account?tab=1"}`)
	if status != http.StatusOK || body["redirect_to"] != "/google/oauth" {
		i.t.Fatalf("connect: %d %v", status, body)
	}
	return b.get("/google/callback?code=ok&state=" + url.QueryEscape(i.google.state)).Header.Get("Location")
}

func (i *identityTest) notice(want string) {
	i.t.Helper()
	select {
	case to := <-i.mailer.sent:
		if to != want {
			i.t.Fatalf("notice went to %s, want %s", to, want)
		}
	case <-time.After(5 * time.Second):
		i.t.Fatal("no notice")
	}
}

func TestIdentities_ConnectAndDisconnect(t *testing.T) {
	i := newIdentityTest(t, true)
	b, user := i.signedIn("dev@example.com")

	if status, body := b.call("DELETE", "/me/identities/github", ""); status != http.StatusConflict || body["code"] != "last_account" {
		t.Fatalf("the only way to sign in: %d %v", status, body)
	}
	if page := i.connectGoogle(b, "g1"); page != "/acme/my-account?connected=google&tab=1" {
		t.Fatalf("landed on %s", page)
	}
	i.notice("dev@example.com")
	_, list := b.call("GET", "/me/identities", "")
	if items := list["data"].([]any); len(items) != 2 || list["can_disconnect"] != true || items[1].(map[string]any)["email"] != "other@example.com" {
		t.Fatalf("unexpected accounts: %v", list)
	}

	// Disconnecting ends other sessions, but not this one.
	other := i.browser("192.0.2.2")
	i.signInWithGitHub(other, 7, "dev@example.com")
	if status, body := b.call("DELETE", "/me/identities/github", ""); status != http.StatusNoContent {
		t.Fatalf("disconnect: %d %v", status, body)
	}
	if other.signedInAs() != "" || b.signedInAs() != "dev@example.com" {
		t.Fatalf("sessions: other %q, own %q", other.signedInAs(), b.signedInAs())
	}
	if status, body := b.call("DELETE", "/me/identities/github", ""); status != http.StatusNotFound || body["code"] != "not_connected" {
		t.Fatalf("again: %d %v", status, body)
	}
	if ids := i.connectedIDs(user); len(ids) != 1 || ids[0] != "g1" {
		t.Fatalf("left with %v", ids)
	}
}

func TestIdentities_RefusesToConnect(t *testing.T) {
	i := newIdentityTest(t, true)
	b, user := i.signedIn("dev@example.com")
	taken := models.ProviderAccount{Provider: models.ProviderGoogle, ID: "taken"}
	if err := i.db.Create(models.NewUserIdentity(i.addUser("other@example.com").ID, taken)).Error; err != nil {
		t.Fatal(err)
	}
	if page := i.connectGoogle(b, "taken"); page != "/acme/my-account?connect_error=account_taken&tab=1" {
		t.Errorf("another user's account: %s", page)
	}
	i.connectGoogle(b, "g1")
	if page := i.connectGoogle(b, "g2"); page != "/acme/my-account?connect_error=other_account_connected&tab=1" {
		t.Errorf("a second Google account: %s", page)
	}
	if ids := i.connectedIDs(user); len(ids) != 2 {
		t.Errorf("connected %v", ids)
	}
	if status, _ := i.browser("192.0.2.3").post("/me/identities/google/connect", `{}`); status != http.StatusUnauthorized {
		t.Errorf("signed out: %d", status)
	}
	if status, _ := b.post("/me/identities/gitlab/connect", `{}`); status != http.StatusNotFound {
		t.Errorf("unknown provider: %d", status)
	}
}

func TestIdentities_ConnectsOnlyToWhoAsked(t *testing.T) {
	i := newIdentityTest(t, true)
	b, user := i.signedIn("dev@example.com")
	i.google.account = models.ProviderAccount{Provider: models.ProviderGoogle, ID: "g1", Email: "new@gmail.com", RunsMailbox: true}
	b.post("/me/identities/google/connect", `{"next":"/acme/my-account"}`)
	other := i.addUser("other@example.com")
	switched := models.NewSession(other.ID)
	if err := i.db.Create(switched).Error; err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{switched.Token, ""} {
		b.cookies[middleware.SessionCookie] = token
		page := b.get("/google/callback?code=ok&state=" + url.QueryEscape(i.google.state)).Header.Get("Location")
		if token != "" && page != "/acme/my-account?connect_error=signed_out" {
			t.Errorf("landed on %s", page)
		}
		if len(i.connectedIDs(user)) != 1 || len(i.connectedIDs(other)) != 0 || i.users() != 2 {
			t.Errorf("connected to someone else")
		}
	}
}

func TestIdentities_CancellingReturnsToThePage(t *testing.T) {
	i := newIdentityTest(t, true)
	b, _ := i.signedIn("dev@example.com")
	b.post("/me/identities/google/connect", `{"next":"/acme/my-account"}`)
	page := b.get("/google/callback?error=access_denied&state=" + url.QueryEscape(i.google.state)).Header.Get("Location")
	if page != "/acme/my-account?connect_error=google-cancelled" {
		t.Errorf("landed on %s", page)
	}
}

func TestIdentities_DisconnectingBothKeepsOne(t *testing.T) {
	i := newIdentityTest(t, true)
	b, user := i.signedIn("dev@example.com")
	i.connectGoogle(b, "g1")
	for _, provider := range []string{"github", "google"} {
		_ = services.DisconnectAccount(t.Context(), i.db, user.ID, provider, 0, false)
	}
	if ids := i.connectedIDs(user); len(ids) != 1 {
		t.Errorf("left with %v", ids)
	}
}

func TestIdentities_SelfHostedPasswordIsAWayIn(t *testing.T) {
	i := newIdentityTest(t, false)
	user := i.addUser("dev@example.com", 7)
	b := i.browser("192.0.2.1")
	i.signInWithGitHub(b, 7, "dev@example.com")
	if status, _ := b.call("DELETE", "/me/identities/github", ""); status != http.StatusConflict {
		t.Fatalf("without a password: %d", status)
	}
	if err := i.db.Model(user).Update("password", "hash").Error; err != nil {
		t.Fatal(err)
	}
	if status, body := b.call("DELETE", "/me/identities/github", ""); status != http.StatusNoContent {
		t.Fatalf("with a password: %d %v", status, body)
	}
}

func TestAccounts_ReviewAfterJoiningAnAccountWithAnotherWayIn(t *testing.T) {
	i := newIdentityTest(t, true)
	i.addUser("dev@example.com", 7)
	b := i.browser("192.0.2.1")
	i.signInWithGoogle(b, "g1", "dev@example.com", false)
	b.post("/code", `{}`)
	status, body := b.post("/code/verify", fmt.Sprintf(`{"code":%q,"next":"/invite"}`, i.mailer.code()))
	if status != http.StatusOK || body["redirect_to"] != "/link-account?next=%2Finvite&review=1" {
		t.Fatalf("got %d %v", status, body)
	}
}

func TestEmailChange(t *testing.T) {
	i := newIdentityTest(t, true)
	b, user := i.signedIn("dev@example.com")

	for body, code := range map[string]string{
		`{"email":"nothing"}`:         "invalid_email",
		`{"email":"DEV@example.com"}`: "same_email",
	} {
		if status, response := b.post("/me/email", body); status != http.StatusBadRequest || response["code"] != code {
			t.Errorf("%s: %d %v", body, status, response)
		}
	}
	if status, body := b.post("/me/email", `{"email":"New@Example.com"}`); status != http.StatusOK || body["email"] != "new@example.com" || i.mailer.to != "new@example.com" {
		t.Fatalf("send: %d %v", status, body)
	}
	code := i.mailer.code()

	// The code changes this account only, and cannot sign anyone in.
	b.expect(code, http.StatusBadRequest, "code_expired")
	thief := i.browser("192.0.2.9")
	i.signInWithGitHub(thief, 9, "thief@example.com")
	thief.cookies["__Host-portr_login"] = b.cookies["__Host-portr_login"]
	if status, body := thief.post("/me/email/verify", fmt.Sprintf(`{"code":%q}`, code)); status != http.StatusBadRequest || body["code"] != "code_expired" {
		t.Fatalf("someone else: %d %v", status, body)
	}
	if status, body := b.post("/me/email/verify", fmt.Sprintf(`{"code":%q}`, otherCode(code))); status != http.StatusBadRequest || body["code"] != "code_wrong" {
		t.Fatalf("wrong code: %d %v", status, body)
	}
	if status, body := b.post("/me/email/verify", fmt.Sprintf(`{"code":%q}`, code)); status != http.StatusOK || body["email"] != "new@example.com" {
		t.Fatalf("verify: %d %v", status, body)
	}
	i.notice("dev@example.com")
	if b.signedInAs() != "new@example.com" || len(i.connectedIDs(user)) != 1 {
		t.Fatalf("signed in as %q", b.signedInAs())
	}

	// GitHub still signs in to the same account.
	i.signInWithGitHub(b, 7, "dev@example.com")
	if b.signedInAs() != "new@example.com" || i.users() != 2 {
		t.Fatalf("GitHub signed in as %q", b.signedInAs())
	}
}

func TestEmailChange_RefusesAnAddressInUseAfterTheCode(t *testing.T) {
	i := newIdentityTest(t, true)
	b, _ := i.signedIn("dev@example.com")
	i.addUser("used@example.com")
	if status, body := b.post("/me/email", `{"email":"used@example.com"}`); status != http.StatusOK {
		t.Fatalf("send: %d %v", status, body)
	}
	if status, body := b.post("/me/email/verify", fmt.Sprintf(`{"code":%q}`, i.mailer.code())); status != http.StatusConflict || body["code"] != "email_taken" {
		t.Fatalf("verify: %d %v", status, body)
	}
	if b.signedInAs() != "dev@example.com" {
		t.Fatalf("signed in as %q", b.signedInAs())
	}
}

func TestEmailChange_ALoginCodeCannotChangeAnAddress(t *testing.T) {
	i := newIdentityTest(t, true)
	b, _ := i.signedIn("dev@example.com")
	code := b.mustSend("other@example.com")
	if status, body := b.post("/me/email/verify", fmt.Sprintf(`{"code":%q}`, code)); status != http.StatusBadRequest || body["code"] != "code_expired" {
		t.Fatalf("got %d %v", status, body)
	}
}

func TestSessionProvesAnAddress(t *testing.T) {
	i := newIdentityTest(t, true)
	proved := func(b *browser) string {
		var session models.Session
		i.db.Where("token = ?", b.cookies[middleware.SessionCookie]).First(&session)
		if session.ProvedEmail != "" && !session.Proves(session.ProvedEmail) {
			t.Error("the proof is not fresh")
		}
		return session.ProvedEmail
	}

	b := i.browser("192.0.2.1")
	for _, step := range []struct {
		name, id, email, want string
		runsMailbox           bool
	}{
		{"new account", "g1", "dev@example.com", "dev@example.com", true},
		{"known account", "g1", "dev@example.com", "dev@example.com", true},
		{"address that Google does not run", "g2", "other@example.com", "", false},
	} {
		i.signInWithGoogle(b, step.id, step.email, step.runsMailbox)
		if got := proved(b); got != step.want {
			t.Errorf("%s proved %q, want %q", step.name, got, step.want)
		}
	}

	// GitHub only says that the address was verified once.
	i.signInWithGitHub(b, 7, "hub@example.com")
	if got := proved(b); b.signedInAs() != "hub@example.com" || got != "" {
		t.Fatalf("GitHub proved %q", got)
	}
	if status, body := b.post("/me/email/confirm", ""); status != http.StatusOK || i.mailer.to != "hub@example.com" {
		t.Fatalf("confirm: %d %v", status, body)
	}
	code := i.mailer.code()
	if status, _ := b.post("/me/email/verify", fmt.Sprintf(`{"code":%q}`, otherCode(code))); status != http.StatusBadRequest || proved(b) != "" {
		t.Fatalf("wrong code: %d, proved %q", status, proved(b))
	}
	if status, body := b.post("/me/email/verify", fmt.Sprintf(`{"code":%q}`, code)); status != http.StatusOK || proved(b) != "hub@example.com" {
		t.Fatalf("right code: %d %v", status, body)
	}
}
