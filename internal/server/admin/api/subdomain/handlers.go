package subdomain

import (
	"errors"
	"fmt"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/support"
	"github.com/amalshaji/portr/internal/utils"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

const invalidSubdomainMessage = "Use 1-63 lowercase letters, numbers, or internal hyphens"

type Handler struct {
	db      *gorm.DB
	service *services.SubdomainService
	config  *serverConfig.AdminConfig
	limit   *middleware.RequestLimit
}

type createInput struct {
	Subdomain string `json:"subdomain"`
}

type reservationResponse struct {
	Subdomain   string                        `json:"subdomain"`
	CreatedAt   string                        `json:"created_at"`
	ClaimStatus services.SubdomainClaimStatus `json:"claim_status"`
	// ReservedBy is only set when the team shares its names, and is empty once
	// the member who reserved it has left.
	ReservedBy string `json:"reserved_by"`
	CanRelease bool   `json:"can_release"`
	// Access is the name's own rule for visitors, public or team. Empty follows
	// the team's rule.
	Access string `json:"access"`
}

func NewHandler(db *gorm.DB, config *serverConfig.AdminConfig) *Handler {
	return &Handler{
		db:      db,
		service: services.NewSubdomainService(db, config.Hosted),
		config:  config,
		limit: middleware.NewRequestLimit(config.ClientIPHeader,
			ratelimit.Rule{Burst: 30, Every: time.Minute},
			ratelimit.Rule{Burst: 100, Every: 10 * time.Second}),
	}
}

func (h *Handler) List(c *fiber.Ctx) error {
	teamUser := middleware.GetCurrentTeamUser(c)
	if teamUser == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Team context required"})
	}

	limit, err := h.service.LimitFor(h.db.WithContext(c.UserContext()), teamUser.TeamID, h.config.ReservedSubdomainLimit)
	var reservations []services.ReservedSubdomain
	if err == nil {
		reservations, err = h.service.List(c.UserContext(), teamUser)
	}
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"code":    "reservation_load_failed",
			"message": "Failed to load reserved subdomains",
		})
	}

	data := make([]reservationResponse, 0, len(reservations))
	for _, item := range reservations {
		data = append(data, responseFor(teamUser, item))
	}

	return c.JSON(fiber.Map{
		"data":        data,
		"count":       len(data),
		"limit":       limit,
		"shared":      h.config.Hosted,
		"base_domain": h.config.TunnelDomain,
	})
}

func (h *Handler) Create(c *fiber.Ctx) error {
	teamUser := middleware.GetCurrentTeamUser(c)
	if teamUser == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Team context required"})
	}

	var input createInput
	if err := c.BodyParser(&input); err != nil {
		return apiError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}

	subdomain := utils.NormalizeSubdomain(input.Subdomain)
	if err := utils.ValidateSubdomain(subdomain); err != nil {
		return apiError(c, fiber.StatusBadRequest, "invalid_subdomain", invalidSubdomainMessage)
	}

	wait, ok := h.limit.AllowNetwork(c)
	if ok {
		wait, ok = h.limit.AllowPerson(teamUser.ID)
	}
	if !ok {
		message := middleware.TooManyRequests(c, wait)
		return apiError(c, fiber.StatusTooManyRequests, "rate_limited", message)
	}

	reservation, err := h.service.Reserve(c.UserContext(), teamUser, subdomain, h.config.ReservedSubdomainLimit)
	if err != nil {
		return h.handleServiceError(c, err)
	}

	reservation.Reservation.TeamUser = teamUser
	return c.Status(fiber.StatusCreated).JSON(responseFor(teamUser, *reservation))
}

// SetAccess changes who can open tunnels on a reserved name.
func (h *Handler) SetAccess(c *fiber.Ctx) error {
	var input struct {
		Access *string `json:"access"`
	}
	if err := c.BodyParser(&input); err != nil || input.Access == nil {
		return apiError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	subdomain := utils.NormalizeSubdomain(c.Params("subdomain"))
	member := middleware.GetCurrentTeamUser(c)
	if err := h.service.SetAccess(c.UserContext(), member.TeamID, subdomain, *input.Access); err != nil {
		return h.handleServiceError(c, err)
	}
	log.Info("Changed who can open a subdomain", "team_id", member.TeamID, "user_id", member.UserID, "subdomain", subdomain, "access", *input.Access)
	return c.JSON(fiber.Map{"subdomain": subdomain, "access": *input.Access})
}

func (h *Handler) Delete(c *fiber.Ctx) error {
	teamUser := middleware.GetCurrentTeamUser(c)
	if teamUser == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Team context required"})
	}

	subdomain := utils.NormalizeSubdomain(c.Params("subdomain"))
	if err := utils.ValidateSubdomain(subdomain); err != nil {
		return apiError(c, fiber.StatusBadRequest, "invalid_subdomain", invalidSubdomainMessage)
	}

	if err := h.service.Release(c.UserContext(), teamUser, subdomain); err != nil {
		return h.handleServiceError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) handleServiceError(c *fiber.Ctx, err error) error {
	var full *services.ReservationLimitError
	switch {
	case errors.Is(err, services.ErrSubdomainBlocked):
		return apiError(c, fiber.StatusBadRequest, "subdomain_blocked", services.BlockedSubdomainMessage)
	case errors.Is(err, services.ErrReservationExists):
		return apiError(c, fiber.StatusConflict, "already_reserved", h.forHolder("You already reserved this subdomain", "Your team already reserved this subdomain"))
	case errors.As(err, &full):
		return apiError(c, fiber.StatusConflict, "reservation_limit_reached", fmt.Sprintf(h.forHolder("You can reserve up to %d subdomains", "Your team can reserve up to %d subdomains. "+support.Contact()+" if it needs more"), full.Limit))
	case errors.Is(err, services.ErrSubdomainUnavailable):
		return apiError(c, fiber.StatusConflict, "subdomain_unavailable", "This subdomain is unavailable")
	case errors.Is(err, services.ErrInvalidTunnelAccess):
		return apiError(c, fiber.StatusBadRequest, "invalid_access", "Choose public or team, or leave it empty to follow the team's rule")
	case errors.Is(err, services.ErrReservationNotFound):
		return apiError(c, fiber.StatusNotFound, "reservation_not_found", "Reserved subdomain not found")
	case errors.Is(err, services.ErrReservationNotYours):
		return apiError(c, fiber.StatusForbidden, "reservation_not_yours", "Ask a team admin to release this subdomain")
	case errors.Is(err, services.ErrReservationUnavailable):
		return apiError(c, fiber.StatusServiceUnavailable, "reservation_busy", "Reservations are busy; try again")
	default:
		return apiError(c, fiber.StatusInternalServerError, "reservation_failed", "Failed to update reserved subdomains")
	}
}

// forHolder picks the wording for who holds reservations on this server.
func (h *Handler) forHolder(member, team string) string {
	if h.config.Hosted {
		return team
	}
	return member
}

func responseFor(teamUser *models.TeamUser, reservation services.ReservedSubdomain) reservationResponse {
	reservedBy := ""
	if member := reservation.Reservation.TeamUser; member != nil {
		reservedBy = member.User.Email
	}
	return reservationResponse{
		ReservedBy:  reservedBy,
		CanRelease:  services.CanRelease(teamUser, &reservation.Reservation),
		Access:      reservation.Reservation.Access,
		Subdomain:   reservation.Reservation.Subdomain,
		CreatedAt:   reservation.Reservation.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		ClaimStatus: reservation.ClaimStatus,
	}
}

func apiError(c *fiber.Ctx, status int, code, message string) error {
	return c.Status(status).JSON(fiber.Map{"code": code, "message": message})
}
