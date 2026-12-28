package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"golang.org/x/oauth2"
)

type githubOAuthService interface {
	IsEnabled() bool
	GetAuthURL(state, verifier string) string
	ExchangeCode(ctx context.Context, code, verifier string) (*oauth2.Token, error)
	GetUser(ctx context.Context, token *oauth2.Token) (*services.GitHubUser, error)
	GetVerifiedEmail(ctx context.Context, token *oauth2.Token, publicEmail string) (string, error)
}

type googleOAuthService interface {
	AuthURL(state, verifier, nonce string) string
	Account(ctx context.Context, code, verifier, nonce string) (models.ProviderAccount, error)
}

// oauthAttempt is one trip to a provider and back. State shows that the answer
// belongs to this browser, verifier and nonce that it belongs to this trip.
type oauthAttempt struct {
	state, verifier, nonce, next string
}

func (h *Handler) GitHubLogin(c *fiber.Ctx) error {
	if h.githubService == nil || !h.githubService.IsEnabled() {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "GitHub authentication is not enabled",
		})
	}
	return h.beginOAuth(c, models.ProviderGitHub, func(attempt oauthAttempt) string {
		return h.githubService.GetAuthURL(attempt.state, attempt.verifier)
	})
}

func (h *Handler) GoogleLogin(c *fiber.Ctx) error {
	if h.googleService == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Google sign-in is not enabled",
		})
	}
	return h.beginOAuth(c, models.ProviderGoogle, func(attempt oauthAttempt) string {
		return h.googleService.AuthURL(attempt.state, attempt.verifier, attempt.nonce)
	})
}

func (h *Handler) beginOAuth(c *fiber.Ctx, provider string, authURL func(oauthAttempt) string) error {
	attempt := oauthAttempt{state: rand.Text(), verifier: oauth2.GenerateVerifier(), nonce: rand.Text()}
	attempt.next, _ = safeNextPath(c.Query("next"))

	sess, err := h.store.Get(c)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to get session",
		})
	}
	sess.Set("oauth_provider", provider)
	sess.Set("oauth_state", attempt.state)
	sess.Set("oauth_verifier", attempt.verifier)
	sess.Set("oauth_nonce", attempt.nonce)
	sess.Set("portr_next_url", attempt.next)
	if err := sess.Save(); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to save session",
		})
	}
	return c.Redirect(authURL(attempt), fiber.StatusFound)
}

// endOAuth returns the attempt that a callback belongs to, or the reason to
// refuse it.
func (h *Handler) endOAuth(c *fiber.Ctx, provider string) (oauthAttempt, string) {
	sess, err := h.store.Get(c)
	if err != nil {
		return oauthAttempt{}, "invalid-session"
	}
	value := func(key string) string {
		text, _ := sess.Get(key).(string)
		return text
	}
	attempt := oauthAttempt{
		state: value("oauth_state"), verifier: value("oauth_verifier"), nonce: value("oauth_nonce"), next: value("portr_next_url"),
	}
	startedWith := value("oauth_provider")
	// Whatever happens next, this attempt cannot be used again.
	if err := sess.Destroy(); err != nil {
		return oauthAttempt{}, "invalid-session"
	}
	if attempt.state == "" || attempt.state != c.Query("state") || startedWith != provider {
		return oauthAttempt{}, "invalid-state"
	}
	return attempt, ""
}

func (h *Handler) GitHubCallback(c *fiber.Ctx) error {
	if h.githubService == nil || !h.githubService.IsEnabled() {
		return refuseLogin(c, "github-disabled")
	}
	attempt, refusal := h.endOAuth(c, models.ProviderGitHub)
	if refusal != "" {
		return refuseLogin(c, refusal)
	}
	code := c.Query("code")
	if code == "" {
		return refuseLogin(c, "no-code")
	}

	ctx := context.Background()
	token, err := h.githubService.ExchangeCode(ctx, code, attempt.verifier)
	if err != nil {
		log.Error("Failed to exchange GitHub code", "error", err)
		return refuseLogin(c, "token-exchange-failed")
	}
	githubUser, err := h.githubService.GetUser(ctx, token)
	if err != nil {
		log.Error("Failed to get GitHub user", "error", err)
		return refuseLogin(c, "user-fetch-failed")
	}

	result, err := newLoginResolver(h.db, h.config.Hosted).resolveGitHub(ctx, h.githubService, githubUser, token)
	return h.finishOAuth(c, attempt, result, err)
}

func (h *Handler) GoogleCallback(c *fiber.Ctx) error {
	if h.googleService == nil {
		return refuseLogin(c, "google-disabled")
	}
	attempt, refusal := h.endOAuth(c, models.ProviderGoogle)
	if refusal != "" {
		return refuseLogin(c, refusal)
	}
	code := c.Query("code")
	if code == "" {
		return refuseLogin(c, "google-cancelled")
	}

	ctx := context.Background()
	account, err := h.googleService.Account(ctx, code, attempt.verifier, attempt.nonce)
	if err != nil {
		log.Error("Failed to sign in with Google", "error", err)
		return refuseLogin(c, "google-failed")
	}

	result, err := newLoginResolver(h.db, h.config.Hosted).resolveGoogle(ctx, account)
	return h.finishOAuth(c, attempt, result, err)
}

// finishOAuth signs the person in, or sends them to prove that an existing
// account is theirs.
func (h *Handler) finishOAuth(c *fiber.Ctx, attempt oauthAttempt, result *loginResult, err error) error {
	if err != nil {
		var deniedErr loginDeniedError
		if errors.As(err, &deniedErr) {
			return refuseLogin(c, deniedErr.Code())
		}
		var verificationErr githubEmailVerificationError
		if errors.As(err, &verificationErr) {
			log.Error("Failed to get verified GitHub email", "error", err)
			return refuseLogin(c, "email-verification-failed")
		}
		log.Error("Database error during login", "error", err)
		return refuseLogin(c, "database-error")
	}

	next, hasNext := safeNextPath(attempt.next)
	if result.Connect != nil {
		loginAttempt, err := h.codes.BeginConnect(c.UserContext(), *result.Connect)
		if err != nil {
			log.Error("Failed to save the account to connect", "error", err)
			return refuseLogin(c, "database-error")
		}
		middleware.SetLoginAttempt(c, loginAttempt, services.LoginCodeLifetime)
		page := middleware.ConnectPath
		if hasNext {
			page += "?next=" + url.QueryEscape(next)
		}
		return c.Redirect(page, fiber.StatusFound)
	}

	if err := h.startSession(c, result.User.ID); err != nil {
		return refuseLogin(c, "session-creation-failed")
	}
	if result.Connected != "" {
		h.sendConnectedNotice(result.User.Email, models.ProviderName(result.Connected))
	}

	switch {
	case hasNext:
		return c.Redirect(next, fiber.StatusFound)
	case result.RedirectTeamSlug != "":
		return c.Redirect("/"+result.RedirectTeamSlug+"/overview", fiber.StatusFound)
	default:
		return c.Redirect(h.landingPath(result.User.ID), fiber.StatusFound)
	}
}

// sendConnectedNotice tells the owner of an account about a new way to sign in.
// They do not wait for it.
func (h *Handler) sendConnectedNotice(email, provider string) {
	body := fmt.Sprintf(`%s was just connected to your Portr account, because someone signed in with a
%s account that has this email address.

If this was you, there is nothing to do. If it was not, check who can sign in to
your %s account.
`, provider, provider, provider)
	go func() {
		if err := h.mailer.Send(context.Background(), email, provider+" is connected to your Portr account", body); err != nil {
			log.Error("Failed to send notice about a connected account", "error", err)
		}
	}()
}

func refuseLogin(c *fiber.Ctx, reason string) error {
	return c.Redirect("/?code="+reason, fiber.StatusFound)
}
