// Package cli connects the command line of someone who approves it in the
// browser, so that nobody has to copy a key.
package cli

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

var (
	validState     = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
	validChallenge = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type Handler struct {
	logins         *services.CLILoginService
	clientIPHeader string
	authorizeLimit *ratelimit.Limiter
	tokenLimit     *ratelimit.Limiter
}

func NewHandler(db *gorm.DB, cfg *serverConfig.AdminConfig) *Handler {
	rule := ratelimit.Rule{Burst: 20, Every: 15 * time.Second}
	return &Handler{
		logins:         services.NewCLILoginService(db),
		clientIPHeader: cfg.ClientIPHeader,
		authorizeLimit: ratelimit.New(rule),
		tokenLimit:     ratelimit.New(rule),
	}
}

// Authorize answers a command line that waits on this person's computer. The
// page calls it after a click and then opens redirect_to.
func (h *Handler) Authorize(c *fiber.Ctx) error {
	var input struct {
		Port      int    `json:"port"`
		State     string `json:"state"`
		Challenge string `json:"challenge"`
		Team      string `json:"team"`
		// Cancel tells the command line to stop waiting.
		Cancel bool `json:"cancel"`
	}
	if err := c.BodyParser(&input); err != nil || input.Port < 1024 || input.Port > 65535 ||
		!validState.MatchString(input.State) || !validChallenge.MatchString(input.Challenge) {
		return codeError(c, fiber.StatusBadRequest, "invalid_request", "This link is not complete. Run portr auth login again")
	}
	if wait, ok := h.authorizeLimit.Take(middleware.ClientNetwork(c, h.clientIPHeader)); !ok {
		return tooMany(c, wait)
	}

	query := url.Values{"state": {input.State}}
	if input.Cancel {
		query.Set("error", "cancelled")
	} else {
		code, err := h.logins.Authorize(c.UserContext(), middleware.GetCurrentUser(c).ID, input.Team, input.Challenge)
		if errors.Is(err, services.ErrTeamNotFound) {
			return codeError(c, fiber.StatusNotFound, "team_not_found", "You are not in this team")
		}
		if err != nil {
			return unavailable(c, err)
		}
		query.Set("code", code)
	}
	// Only the port comes from the request, so this always leads to the
	// person's own computer.
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(fiber.Map{"redirect_to": fmt.Sprintf("http://127.0.0.1:%d/callback?%s", input.Port, query.Encode())})
}

// Token gives the command line its key in return for the code and the secret.
func (h *Handler) Token(c *fiber.Ctx) error {
	if wait, ok := h.tokenLimit.Take(middleware.ClientNetwork(c, h.clientIPHeader)); !ok {
		return tooMany(c, wait)
	}
	var input struct {
		Code   string `json:"code"`
		Secret string `json:"secret"`
	}
	if err := c.BodyParser(&input); err != nil || input.Code == "" || input.Secret == "" {
		return codeError(c, fiber.StatusBadRequest, "invalid_request", "A code and a secret are needed")
	}
	teamUser, err := h.logins.Exchange(c.UserContext(), input.Code, input.Secret)
	if errors.Is(err, services.ErrCLILoginCodeInvalid) {
		return codeError(c, fiber.StatusBadRequest, "code_invalid", "This login was already used or has expired. Run portr auth login again")
	}
	if err != nil {
		return unavailable(c, err)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(fiber.Map{"secret_key": teamUser.SecretKey, "team_name": teamUser.Team.Name})
}

func tooMany(c *fiber.Ctx, wait time.Duration) error {
	message := middleware.TooManyRequests(c, wait)
	return c.JSON(fiber.Map{"code": "rate_limited", "message": message})
}

func unavailable(c *fiber.Ctx, err error) error {
	log.Error("Failed to connect a command line", "error", err)
	return codeError(c, fiber.StatusServiceUnavailable, "unavailable", "Service unavailable, please try again later")
}

func codeError(c *fiber.Ctx, status int, code, message string) error {
	return c.Status(status).JSON(fiber.Map{"code": code, "message": message})
}
