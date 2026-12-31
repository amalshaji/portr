// Package teamdomain serves auto signup on hosted servers, where a team lets
// people join by the domain of their email address.
package teamdomain

import (
	"errors"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type Handler struct {
	domains *services.TeamDomainService
}

func NewHandler(db *gorm.DB, cfg *serverConfig.AdminConfig) *Handler {
	return &Handler{domains: services.NewTeamDomainService(db, services.NewMailer(cfg))}
}

type domainResponse struct {
	ID        uint       `json:"id"`
	Domain    string     `json:"domain"`
	TXTRecord string     `json:"txt_record"`
	Verified  bool       `json:"verified"`
	CheckedAt *time.Time `json:"checked_at"`
}

func responseFor(domain *models.TeamDomain) domainResponse {
	return domainResponse{
		ID:        domain.ID,
		Domain:    domain.Domain,
		TXTRecord: domain.Record(),
		Verified:  domain.IsVerified(),
		CheckedAt: domain.CheckedAt,
	}
}

func (h *Handler) Get(c *fiber.Ctx) error {
	team := middleware.GetCurrentTeamUser(c).Team
	return h.settings(c, team.ID, team.AutoSignup)
}

func (h *Handler) settings(c *fiber.Ctx, teamID uint, enabled bool) error {
	domains, err := h.domains.List(c.UserContext(), teamID)
	if err != nil {
		return domainError(c, err)
	}
	items := make([]domainResponse, 0, len(domains))
	for i := range domains {
		items = append(items, responseFor(&domains[i]))
	}
	return c.JSON(fiber.Map{"enabled": enabled, "domains": items})
}

func (h *Handler) Update(c *fiber.Ctx) error {
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.BodyParser(&input); err != nil || input.Enabled == nil {
		return codeError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	teamID := middleware.GetCurrentTeamUser(c).TeamID
	if err := h.domains.SetEnabled(c.UserContext(), teamID, *input.Enabled); err != nil {
		return domainError(c, err)
	}
	return h.settings(c, teamID, *input.Enabled)
}

func (h *Handler) Add(c *fiber.Ctx) error {
	var input struct {
		Domain string `json:"domain"`
	}
	if err := c.BodyParser(&input); err != nil {
		return codeError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	domain, err := h.domains.Add(c.UserContext(), middleware.GetCurrentTeamUser(c).TeamID, input.Domain)
	if err != nil {
		return domainError(c, err)
	}
	return c.Status(fiber.StatusCreated).JSON(responseFor(domain))
}

func (h *Handler) Verify(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return domainError(c, services.ErrDomainNotFound)
	}
	domain, err := h.domains.Verify(c.UserContext(), middleware.GetCurrentTeamUser(c).TeamID, uint(id))
	if err != nil {
		return domainError(c, err)
	}
	return c.JSON(responseFor(domain))
}

func (h *Handler) Remove(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return domainError(c, services.ErrDomainNotFound)
	}
	if err := h.domains.Remove(c.UserContext(), middleware.GetCurrentTeamUser(c).TeamID, uint(id)); err != nil {
		return domainError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// ListOpen returns the teams that the user can join by their address.
func (h *Handler) ListOpen(c *fiber.Ctx) error {
	user, session := middleware.GetCurrentUser(c), middleware.GetCurrentSession(c)
	teams, err := h.domains.Open(c.UserContext(), user)
	if err != nil {
		return domainError(c, err)
	}
	items := make([]fiber.Map, 0, len(teams))
	for _, team := range teams {
		items = append(items, fiber.Map{"id": team.ID, "name": team.Name})
	}
	return c.JSON(fiber.Map{"data": items, "email": user.Email, "email_confirmed": session.Proves(user.Email)})
}

func (h *Handler) Join(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return domainError(c, services.ErrCannotJoin)
	}
	team, err := h.domains.Join(c.UserContext(), middleware.GetCurrentUser(c), middleware.GetCurrentSession(c), uint(id))
	if err != nil {
		return domainError(c, err)
	}
	return c.JSON(fiber.Map{"redirect_to": "/" + team.Slug + "/overview"})
}

func domainError(c *fiber.Ctx, err error) error {
	var limited *services.RateLimitError
	var refusal *teamrules.Refusal
	switch {
	case errors.As(err, &refusal):
		return codeError(c, fiber.StatusForbidden, refusal.Code, refusal.Message)
	case errors.As(err, &limited):
		message := middleware.TooManyRequests(c, limited.Wait)
		return c.JSON(fiber.Map{"code": "rate_limited", "message": message})
	case errors.Is(err, services.ErrInvalidDomain):
		return codeError(c, fiber.StatusBadRequest, "invalid_domain", "Enter a domain such as example.com")
	case errors.Is(err, services.ErrPublicEmailDomain):
		return codeError(c, fiber.StatusBadRequest, "public_domain", "Anyone can get an address on this domain. Use a domain that belongs to your team")
	case errors.Is(err, services.ErrDomainExists):
		return codeError(c, fiber.StatusConflict, "domain_exists", "Your team already has this domain")
	case errors.Is(err, services.ErrTooManyDomains):
		return codeError(c, fiber.StatusConflict, "too_many_domains", "Your team has too many domains. Remove one first")
	case errors.Is(err, services.ErrDomainNotFound):
		return codeError(c, fiber.StatusNotFound, "domain_not_found", "This domain is not in your team's list")
	case errors.Is(err, services.ErrRecordNotFound):
		return codeError(c, fiber.StatusConflict, "record_not_found", "The TXT record was not found. New records can take a while to appear")
	case errors.Is(err, services.ErrDNSUnavailable):
		return codeError(c, fiber.StatusBadGateway, "dns_unavailable", "The domain could not be looked up. Try again in a moment")
	case errors.Is(err, services.ErrNoVerifiedDomain):
		return codeError(c, fiber.StatusConflict, "no_verified_domain", "Verify a domain first")
	case errors.Is(err, services.ErrCannotJoin):
		return codeError(c, fiber.StatusNotFound, "cannot_join", "You cannot join this team by yourself. Ask one of its admins for an invite")
	case errors.Is(err, services.ErrEmailNotProved):
		return codeError(c, fiber.StatusConflict, "email_not_confirmed", "Confirm your email address first")
	default:
		log.Error("Failed to handle auto signup", "error", err)
		return codeError(c, fiber.StatusServiceUnavailable, "unavailable", "Service unavailable, please try again later")
	}
}

func codeError(c *fiber.Ctx, status int, code, message string) error {
	return c.Status(status).JSON(fiber.Map{"code": code, "message": message})
}
