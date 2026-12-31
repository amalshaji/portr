package auth

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/admin/services"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
)

const expiredCodeMessage = "This code no longer works. Sign in again to get a new one"

// codeLimit limits emailed codes. The limits per address and network are the
// strict ones, so that strangers cannot easily use up someone else's.
type codeLimit struct {
	sentAddressNetwork *ratelimit.Limiter
	sentAddress        *ratelimit.Limiter
	sentNetwork        *ratelimit.Limiter
	sentTotal          *ratelimit.Limiter
	triedNetwork       *ratelimit.Limiter
	// These add up wrong codes over every code sent to an address, since asking
	// for a new code gives five more tries.
	wrongAddressNetwork *ratelimit.Limiter
	wrongAddress        *ratelimit.Limiter
}

func newCodeLimit() *codeLimit {
	return &codeLimit{
		sentAddressNetwork:  ratelimit.New(ratelimit.Rule{Burst: 5, Every: 5 * time.Minute}),
		sentAddress:         ratelimit.New(ratelimit.Rule{Burst: 30, Every: 5 * time.Minute}),
		sentNetwork:         ratelimit.New(ratelimit.Rule{Burst: 30, Every: time.Minute}),
		sentTotal:           ratelimit.New(ratelimit.Rule{Burst: 300, Every: 2 * time.Second}),
		triedNetwork:        ratelimit.New(ratelimit.Rule{Burst: 50, Every: 20 * time.Second}),
		wrongAddressNetwork: ratelimit.New(ratelimit.Rule{Burst: 25, Every: 30 * time.Minute}),
		wrongAddress:        ratelimit.New(ratelimit.Rule{Burst: 100, Every: 10 * time.Minute}),
	}
}

func (l *codeLimit) allowSend(network, email string) (time.Duration, bool) {
	if wait, ok := l.sentNetwork.Take(network); !ok {
		return wait, false
	}
	if wait, ok := l.sentAddressNetwork.Take(network + " " + email); !ok {
		return wait, false
	}
	if wait, ok := l.sentAddress.Take(email); !ok {
		return wait, false
	}
	return l.sentTotal.Take("all")
}

func (l *codeLimit) allowTry(network, email string) (time.Duration, bool) {
	if wait, ok := l.wrongAddressNetwork.Take(network + " " + email); !ok {
		return wait, false
	}
	return l.wrongAddress.Take(email)
}

// returnTry is for tries that did not turn out to be wrong.
func (l *codeLimit) returnTry(network, email string) {
	l.wrongAddressNetwork.Return(network + " " + email)
	l.wrongAddress.Return(email)
}

// SendCode emails a code to someone who has just signed in with a GitHub or
// Google account that is not connected yet. It is not a way to sign in by itself.
// The answer does not depend on whether the address has an account.
func (h *Handler) SendCode(c *fiber.Ctx) error {
	var input struct {
		// Email replaces the address that the provider gave.
		Email string `json:"email"`
	}
	if err := c.BodyParser(&input); err != nil {
		return codeError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	waiting, err := h.codes.Find(c.UserContext(), middleware.LoginAttempt(c))
	if err == nil && waiting.Account.ID == "" {
		err = services.ErrLoginCodeGone
	}
	if err != nil {
		return h.signInError(c, err)
	}
	email := models.NormalizeEmail(input.Email)
	if email == "" {
		email = waiting.Email
	}
	if len(email) > maxEmailLength || !models.IsValidEmail(email) {
		return codeError(c, fiber.StatusBadRequest, "invalid_email", "Enter a valid email address")
	}

	if wait, ok := h.codeLimit.allowSend(middleware.ClientNetwork(c, h.config.ClientIPHeader), email); !ok {
		return tooManyCodes(c, wait)
	}

	attempt, code, err := h.codes.Create(c.UserContext(), email, middleware.LoginAttempt(c), waiting.Account)
	if err != nil {
		log.Error("Failed to create login code", "error", err)
		return codeError(c, fiber.StatusServiceUnavailable, "unavailable", "Service unavailable, please try again later")
	}
	if err := h.mailer.Send(c.UserContext(), email, "Your Portr sign-in code", loginCodeEmail(code)); err != nil {
		log.Error("Failed to send login code", "error", err)
		if err := h.codes.Unsend(c.UserContext(), attempt); err != nil {
			log.Error("Failed to cancel login code", "error", err)
		}
		// Asking again must not need another trip to GitHub or Google.
		middleware.SetLoginAttempt(c, attempt, services.LoginCodeLifetime)
		return codeError(c, fiber.StatusBadGateway, "email_not_sent", "The email could not be sent. Try again in a moment")
	}

	middleware.SetLoginAttempt(c, attempt, services.LoginCodeLifetime)
	return c.JSON(fiber.Map{
		"email":      email,
		"expires_in": int(services.LoginCodeLifetime.Seconds()),
	})
}

func loginCodeEmail(code string) string {
	return fmt.Sprintf(`Your Portr sign-in code is:

%s

Enter it in the browser where you asked for it. It works once, for %d minutes.

If you did not ask for this code, ignore this email. Do not share the code with
anyone. Portr will never ask you for it.
`, code, int(services.LoginCodeLifetime.Minutes()))
}

// GetCode tells the page what this browser is waiting for: the address, whether
// a code was sent to it, and the account that the code will connect.
func (h *Handler) GetCode(c *fiber.Ctx) error {
	waiting, err := h.codes.Find(c.UserContext(), middleware.LoginAttempt(c))
	if errors.Is(err, services.ErrLoginCodeGone) {
		return codeError(c, fiber.StatusNotFound, "code_expired", expiredCodeMessage)
	}
	if err != nil {
		return h.signInError(c, err)
	}
	response := fiber.Map{
		"email":      waiting.Email,
		"sent":       waiting.CodeHash != "",
		"expires_in": int(time.Until(waiting.ExpiresAt).Seconds()),
		"connect":    nil,
		// The provider's own address already has an account. Without one the
		// person typed the address, and only the code may tell them.
		"has_account": waiting.Account.Email != "",
	}
	if waiting.Account.ID != "" {
		response["connect"] = fiber.Map{"provider": waiting.Account.Provider, "name": waiting.Account.Name}
	}
	return c.JSON(response)
}

// VerifyCode connects the waiting account and signs the person in.
func (h *Handler) VerifyCode(c *fiber.Ctx) error {
	var input struct {
		Code string `json:"code"`
		Next string `json:"next"`
	}
	if err := c.BodyParser(&input); err != nil {
		return codeError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	// People paste codes with spaces around or inside them.
	code := strings.Join(strings.Fields(input.Code), "")
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return codeError(c, fiber.StatusBadRequest, "code_wrong", "Enter the 6 digits from the email")
	}

	network := middleware.ClientNetwork(c, h.config.ClientIPHeader)
	if wait, ok := h.codeLimit.triedNetwork.Take(network); !ok {
		return tooManyCodes(c, wait)
	}

	attempt := middleware.LoginAttempt(c)
	waiting, err := h.codes.Find(c.UserContext(), attempt)
	if err != nil {
		return h.signInError(c, err)
	}
	email := waiting.Email
	if wait, ok := h.codeLimit.allowTry(network, email); !ok {
		return tooManyCodes(c, wait)
	}
	user, err := h.codes.SignIn(c.UserContext(), attempt, code)
	if !errors.Is(err, services.ErrLoginCodeWrong) && !errors.Is(err, services.ErrLoginCodeGone) {
		h.codeLimit.returnTry(network, email)
	}
	provider := models.ProviderName(waiting.Account.Provider)
	switch {
	case errors.Is(err, services.ErrOtherAccountConnected):
		return codeError(c, fiber.StatusConflict, "other_account_connected",
			fmt.Sprintf("Your Portr account is already connected to a different %s account. Sign in with that one", provider))
	case errors.Is(err, services.ErrAccountTaken):
		return codeError(c, fiber.StatusConflict, "account_taken",
			fmt.Sprintf("This %s account is already connected to another Portr account", provider))
	case err != nil:
		return h.signInError(c, err)
	}
	h.codeLimit.triedNetwork.Return(network)

	middleware.ClearLoginAttempt(c)
	if err := h.startSession(c, user.ID, email); err != nil {
		log.Error("Failed to create session", "error", err)
		return codeError(c, fiber.StatusServiceUnavailable, "unavailable", "Service unavailable, please try again later")
	}
	next, _ := safeNextPath(input.Next)
	redirectTo := h.reviewPage(user.ID, next)
	if redirectTo == "" {
		redirectTo = next
	}
	if redirectTo == "" {
		redirectTo = h.landingPath(user.ID)
	}
	return c.JSON(fiber.Map{"redirect_to": redirectTo})
}

func (h *Handler) signInError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, services.ErrLoginCodeWrong):
		return codeError(c, fiber.StatusBadRequest, "code_wrong", "That code is not right. Check it and try again")
	case errors.Is(err, services.ErrLoginCodeGone):
		return codeError(c, fiber.StatusBadRequest, "code_expired", expiredCodeMessage)
	default:
		log.Error("Failed to sign in with a code", "error", err)
		return codeError(c, fiber.StatusServiceUnavailable, "unavailable", "Service unavailable, please try again later")
	}
}

func tooManyCodes(c *fiber.Ctx, wait time.Duration) error {
	message := middleware.TooManyRequests(c, wait)
	return c.JSON(fiber.Map{"code": "rate_limited", "message": message})
}

func codeError(c *fiber.Ctx, status int, code, message string) error {
	return c.Status(status).JSON(fiber.Map{"code": code, "message": message})
}
