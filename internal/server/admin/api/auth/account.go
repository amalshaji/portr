package auth

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
)

type identityResponse struct {
	Provider    string    `json:"provider"`
	Name        string    `json:"name"`
	Email       string    `json:"email"`
	AvatarURL   string    `json:"avatar_url"`
	ConnectedAt time.Time `json:"connected_at"`
}

// ListIdentities returns the accounts that the user signs in with.
func (h *Handler) ListIdentities(c *fiber.Ctx) error {
	user := middleware.GetCurrentUser(c)
	var identities []models.UserIdentity
	if err := h.db.WithContext(c.UserContext()).Where("user_id = ?", user.ID).Order("provider").Find(&identities).Error; err != nil {
		return accountUnavailable(c, err)
	}
	items := make([]identityResponse, 0, len(identities))
	for _, identity := range identities {
		items = append(items, identityResponse{
			Provider:    identity.Provider,
			Name:        identity.Name,
			Email:       identity.Email,
			AvatarURL:   identity.AvatarURL,
			ConnectedAt: identity.CreatedAt.UTC(),
		})
	}
	return c.JSON(fiber.Map{
		"data":           items,
		"can_disconnect": len(items) > 1 || h.passwordWorks(user),
	})
}

func (h *Handler) passwordWorks(user *models.User) bool {
	return !h.config.Hosted && user.Password != nil
}

// ConnectIdentity returns the provider's address, where the user chooses the
// account to connect. The provider sends them back to next.
func (h *Handler) ConnectIdentity(c *fiber.Ctx) error {
	provider := c.Params("provider")
	enabled := provider == models.ProviderGitHub && h.githubService != nil && h.githubService.IsEnabled() ||
		provider == models.ProviderGoogle && h.googleService != nil
	if !enabled {
		return codeError(c, fiber.StatusNotFound, "provider_disabled", "This way to sign in is not available")
	}
	var input struct {
		Next string `json:"next"`
	}
	if err := c.BodyParser(&input); err != nil {
		return codeError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	address, err := h.beginOAuth(c, provider, input.Next, middleware.GetCurrentUser(c).ID)
	if err != nil {
		return accountUnavailable(c, err)
	}
	return c.JSON(fiber.Map{"redirect_to": address})
}

// finishConnect connects the account that the user chose at the provider.
func (h *Handler) finishConnect(c *fiber.Ctx, attempt oauthAttempt, account models.ProviderAccount) error {
	// The person may have signed out or switched accounts meanwhile.
	user := middleware.GetCurrentUser(c)
	if user == nil || user.ID != attempt.connectTo {
		return returnToAccount(c, attempt, "connect_error", "signed_out")
	}
	err := services.ConnectAccount(c.UserContext(), h.db, user.ID, account)
	switch {
	case errors.Is(err, services.ErrOtherAccountConnected):
		return returnToAccount(c, attempt, "connect_error", "other_account_connected")
	case errors.Is(err, services.ErrAccountTaken):
		return returnToAccount(c, attempt, "connect_error", "account_taken")
	case err != nil:
		log.Error("Failed to connect account", "error", err)
		return returnToAccount(c, attempt, "connect_error", "unavailable")
	}
	h.sendConnectedNotice(user.Email, models.ProviderName(account.Provider))
	return returnToAccount(c, attempt, "connected", account.Provider)
}

func returnToAccount(c *fiber.Ctx, attempt oauthAttempt, key, value string) error {
	page, err := url.Parse(attempt.next)
	if err != nil || attempt.next == "" {
		page = &url.URL{Path: "/"}
	}
	query := page.Query()
	query.Set(key, value)
	page.RawQuery = query.Encode()
	return c.Redirect(page.String(), fiber.StatusFound)
}

func (h *Handler) DisconnectIdentity(c *fiber.Ctx) error {
	user, session := middleware.GetCurrentUser(c), middleware.GetCurrentSession(c)
	provider := c.Params("provider")
	err := services.DisconnectAccount(c.UserContext(), h.db, user.ID, provider, session.ID, !h.config.Hosted)
	switch {
	case errors.Is(err, services.ErrAccountNotConnected):
		return codeError(c, fiber.StatusNotFound, "not_connected", "This account is not connected")
	case errors.Is(err, services.ErrLastAccount):
		return codeError(c, fiber.StatusConflict, "last_account", "This is your only way to sign in. Connect another account first")
	case err != nil:
		return accountUnavailable(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// reviewPage is where people check who else can sign in, after they connected
// an account to one that already had another. Whoever made the account may not
// be the person who reads its mail today. It is empty when there is nothing to
// check.
func (h *Handler) reviewPage(userID uint, next string) string {
	var count int64
	if err := h.db.Model(&models.UserIdentity{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
		log.Error("Failed to count connected accounts", "error", err)
	}
	if !h.config.Hosted || count < 2 {
		return ""
	}
	query := url.Values{"review": {"1"}}
	if next != "" {
		query.Set("next", next)
	}
	return middleware.ConnectPath + "?" + query.Encode()
}

// SendEmailConfirm emails a code to the user's own address, for what needs the
// address to be theirs today.
func (h *Handler) SendEmailConfirm(c *fiber.Ctx) error {
	return h.sendAddressCode(c, models.NormalizeEmail(middleware.GetCurrentUser(c).Email), "Confirm your email address")
}

// SendEmailChange emails a code to the address that the user wants to have.
func (h *Handler) SendEmailChange(c *fiber.Ctx) error {
	user := middleware.GetCurrentUser(c)
	var input struct {
		Email string `json:"email"`
	}
	if err := c.BodyParser(&input); err != nil {
		return codeError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	email := models.NormalizeEmail(input.Email)
	if len(email) > maxEmailLength || !models.IsValidEmail(email) {
		return codeError(c, fiber.StatusBadRequest, "invalid_email", "Enter a valid email address")
	}
	if email == models.NormalizeEmail(user.Email) {
		return codeError(c, fiber.StatusBadRequest, "same_email", "This is already your email address")
	}
	return h.sendAddressCode(c, email, "Confirm your new email address")
}

func (h *Handler) sendAddressCode(c *fiber.Ctx, email, subject string) error {
	user := middleware.GetCurrentUser(c)
	if wait, ok := h.codeLimit.allowSend(middleware.ClientNetwork(c, h.config.ClientIPHeader), email); !ok {
		return tooManyCodes(c, wait)
	}

	// Whether someone else has the address is only told to people who can read
	// its mail.
	attempt, code, err := h.codes.CreateEmailChange(c.UserContext(), user.ID, email, middleware.LoginAttempt(c))
	if err != nil {
		return accountUnavailable(c, err)
	}
	if err := h.mailer.Send(c.UserContext(), email, subject, addressEmail(code)); err != nil {
		log.Error("Failed to send address code", "error", err)
		if err := h.codes.Unsend(c.UserContext(), attempt); err != nil {
			log.Error("Failed to cancel address code", "error", err)
		}
		return codeError(c, fiber.StatusBadGateway, "email_not_sent", "The email could not be sent. Try again in a moment")
	}
	middleware.SetLoginAttempt(c, attempt, services.LoginCodeLifetime)
	return c.JSON(fiber.Map{"email": email, "expires_in": int(services.LoginCodeLifetime.Seconds())})
}

func addressEmail(code string) string {
	return fmt.Sprintf(`Your code to use this address for your Portr account is:

%s

Enter it in the browser where you asked for it. It works once, for %d minutes.

If you did not ask for this code, ignore this email. Do not share the code with
anyone. Portr will never ask you for it.
`, code, int(services.LoginCodeLifetime.Minutes()))
}

// VerifyEmail uses the code from SendEmailChange or SendEmailConfirm.
func (h *Handler) VerifyEmail(c *fiber.Ctx) error {
	user := middleware.GetCurrentUser(c)
	var input struct {
		Code string `json:"code"`
	}
	if err := c.BodyParser(&input); err != nil {
		return codeError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	code := strings.Join(strings.Fields(input.Code), "")
	network := middleware.ClientNetwork(c, h.config.ClientIPHeader)
	if wait, ok := h.codeLimit.triedNetwork.Take(network); !ok {
		return tooManyCodes(c, wait)
	}
	attempt := middleware.LoginAttempt(c)
	email, err := h.codes.FindEmailChange(c.UserContext(), user.ID, attempt)
	if err == nil {
		if wait, ok := h.codeLimit.allowTry(network, email); !ok {
			return tooManyCodes(c, wait)
		}
		_, err = h.codes.ChangeEmail(c.UserContext(), user.ID, attempt, code)
		if !errors.Is(err, services.ErrLoginCodeWrong) && !errors.Is(err, services.ErrLoginCodeGone) {
			h.codeLimit.returnTry(network, email)
		}
	}
	switch {
	case errors.Is(err, services.ErrEmailTaken):
		return codeError(c, fiber.StatusConflict, "email_taken", "Another Portr account uses this address")
	case errors.Is(err, services.ErrLoginCodeGone):
		return codeError(c, fiber.StatusBadRequest, "code_expired", "This code no longer works. Ask for a new one")
	case err != nil:
		return h.signInError(c, err)
	}
	h.codeLimit.triedNetwork.Return(network)
	middleware.ClearLoginAttempt(c)
	session := middleware.GetCurrentSession(c)
	session.Prove(email)
	if err := h.db.WithContext(c.UserContext()).Model(&models.Session{}).Where("id = ?", session.ID).
		Updates(map[string]any{"proved_email": session.ProvedEmail, "proved_at": session.ProvedAt}).Error; err != nil {
		return accountUnavailable(c, err)
	}
	if email == models.NormalizeEmail(user.Email) {
		return c.JSON(fiber.Map{"email": email})
	}
	h.sendNotice(user.Email, "Your Portr email address was changed", fmt.Sprintf(`The email address of your Portr account was just changed to %s.

If this was you, there is nothing to do. If it was not, contact Portr support.
`, email))
	return c.JSON(fiber.Map{"email": email})
}

func accountUnavailable(c *fiber.Ctx, err error) error {
	log.Error("Failed to manage an account", "error", err)
	return codeError(c, fiber.StatusServiceUnavailable, "unavailable", "Service unavailable, please try again later")
}
