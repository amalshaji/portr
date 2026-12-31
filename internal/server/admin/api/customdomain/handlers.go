// Package customdomain serves the addresses that teams bring for their tunnels.
package customdomain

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
	domains *services.CustomDomainService
}

func NewHandler(db *gorm.DB, cfg *serverConfig.AdminConfig) *Handler {
	return &Handler{domains: services.NewCustomDomainService(db, cfg)}
}

type domainInput struct {
	Domain    string `json:"domain"`
	Subdomain string `json:"subdomain"`
}

type domainResponse struct {
	ID     uint   `json:"id"`
	Domain string `json:"domain"`
	// Subdomain is empty once the team has released it. The address does not
	// work then.
	Subdomain   string `json:"subdomain"`
	CNAMETarget string `json:"cname_target"`
	// Zone is the domain that the team registered, where the record goes.
	Zone         string     `json:"zone"`
	Status       string     `json:"status"`
	FailingSince *time.Time `json:"failing_since"`
	CheckedAt    *time.Time `json:"checked_at"`
}

func (h *Handler) responseFor(domain *models.CustomDomain) domainResponse {
	response := domainResponse{
		ID:           domain.ID,
		Domain:       domain.Domain,
		CNAMETarget:  h.domains.Target(domain),
		Zone:         services.RegisteredDomain(domain.Domain),
		Status:       domain.Status(),
		FailingSince: domain.FailingSince,
		CheckedAt:    domain.CheckedAt,
	}
	if domain.Reservation != nil {
		response.Subdomain = domain.Reservation.Subdomain
	}
	return response
}

func (h *Handler) List(c *fiber.Ctx) error {
	domains, err := h.domains.List(c.UserContext(), middleware.GetCurrentTeamUser(c).TeamID)
	if err != nil {
		return domainError(c, err)
	}
	items := make([]domainResponse, 0, len(domains))
	for i := range domains {
		items = append(items, h.responseFor(&domains[i]))
	}
	return c.JSON(fiber.Map{"count": len(items), "data": items})
}

func (h *Handler) Create(c *fiber.Ctx) error {
	var input domainInput
	if err := c.BodyParser(&input); err != nil {
		return codeError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	domain, err := h.domains.Add(c.UserContext(), middleware.GetCurrentTeamUser(c).TeamID, input.Domain, input.Subdomain)
	if err != nil {
		return domainError(c, err)
	}
	return c.Status(fiber.StatusCreated).JSON(h.responseFor(domain))
}

// Update points the address at another reserved subdomain.
func (h *Handler) Update(c *fiber.Ctx) error {
	var input domainInput
	if err := c.BodyParser(&input); err != nil {
		return codeError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return domainError(c, services.ErrDomainNotFound)
	}
	domain, err := h.domains.SetSubdomain(c.UserContext(), middleware.GetCurrentTeamUser(c).TeamID, uint(id), input.Subdomain)
	if err != nil {
		return domainError(c, err)
	}
	return c.JSON(h.responseFor(domain))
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
	return c.JSON(h.responseFor(domain))
}

func (h *Handler) Delete(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return domainError(c, services.ErrDomainNotFound)
	}
	if err := h.domains.Remove(c.UserContext(), middleware.GetCurrentTeamUser(c).TeamID, uint(id)); err != nil {
		return domainError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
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
	case errors.Is(err, services.ErrTeamNotFound):
		return codeError(c, fiber.StatusNotFound, "team_missing", "This team no longer exists")
	case errors.Is(err, services.ErrInvalidDomain):
		return codeError(c, fiber.StatusBadRequest, "invalid_domain", "Enter an address such as dev.example.com")
	case errors.Is(err, services.ErrBareDomain):
		return codeError(c, fiber.StatusBadRequest, "bare_domain", "Put a name in front, such as dev.example.com")
	case errors.Is(err, services.ErrPortrDomain):
		return codeError(c, fiber.StatusBadRequest, "portr_domain", "This address belongs to Portr. Use a domain of your own")
	case errors.Is(err, services.ErrNotReserved):
		return codeError(c, fiber.StatusBadRequest, "subdomain_not_reserved", "Reserve this subdomain for your team first")
	case errors.Is(err, services.ErrDomainExists):
		return codeError(c, fiber.StatusConflict, "domain_exists", "Your team already has this address")
	case errors.Is(err, services.ErrDomainNotFound):
		return codeError(c, fiber.StatusNotFound, "domain_not_found", "This address is not in your team's list")
	case errors.Is(err, services.ErrCNAMEMissing):
		return codeError(c, fiber.StatusConflict, "record_not_found", "The CNAME record was not found. New records can take a while to appear. If your DNS provider can proxy traffic, turn that off for this record")
	case errors.Is(err, services.ErrDNSUnavailable):
		return codeError(c, fiber.StatusBadGateway, "dns_unavailable", "The address could not be looked up. Try again in a moment")
	default:
		log.Error("Failed to handle custom domain", "error", err)
		return codeError(c, fiber.StatusServiceUnavailable, "unavailable", "Service unavailable, please try again later")
	}
}

func codeError(c *fiber.Ctx, status int, code, message string) error {
	return c.Status(status).JSON(fiber.Map{"code": code, "message": message})
}
