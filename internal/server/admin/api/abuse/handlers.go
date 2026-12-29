// Package abuse takes reports about tunnels from anyone, signed in or not.
package abuse

import (
	"errors"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type Handler struct {
	reports *services.AbuseService
	// limit is for one network. total protects the staff's mailbox from many.
	limit *middleware.RequestLimit
	total *ratelimit.Limiter
}

func NewHandler(db *gorm.DB, cfg *serverConfig.AdminConfig) *Handler {
	perNetwork := ratelimit.Rule{Burst: 5, Every: 10 * time.Minute}
	return &Handler{
		reports: services.NewAbuseService(db, cfg),
		limit:   middleware.NewRequestLimit(cfg.ClientIPHeader, perNetwork, perNetwork),
		total:   ratelimit.New(ratelimit.Rule{Burst: 100, Every: time.Minute}),
	}
}

// Report emails a report to staff. The answer never says whether the address
// belongs to a team.
func (h *Handler) Report(c *fiber.Ctx) error {
	var input struct {
		Address string `json:"address"`
		Details string `json:"details"`
		Email   string `json:"email"`
	}
	if err := c.BodyParser(&input); err != nil {
		return refuse(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	report := services.AbuseReport{Address: input.Address, Details: input.Details, Email: input.Email}
	if err := report.Check(); err != nil {
		return reportError(c, err)
	}
	wait, ok := h.limit.AllowNetwork(c)
	if ok {
		wait, ok = h.total.Take("all")
	}
	if !ok {
		message := middleware.TooManyRequests(c, wait)
		return c.JSON(fiber.Map{"error": message, "code": "rate_limited"})
	}
	if err := h.reports.Send(c.UserContext(), &report); err != nil {
		return reportError(c, err)
	}
	return c.JSON(fiber.Map{"status": "ok"})
}

func reportError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, services.ErrReportAddress):
		return refuse(c, fiber.StatusBadRequest, "invalid_address", "Enter the address of the tunnel")
	case errors.Is(err, services.ErrReportDetails):
		return refuse(c, fiber.StatusBadRequest, "invalid_details", "Describe the problem in up to 5,000 characters")
	case errors.Is(err, services.ErrInvalidEmail):
		return refuse(c, fiber.StatusBadRequest, "invalid_email", "Enter a valid email address, or leave it empty")
	case errors.Is(err, services.ErrReportNotSent):
		return refuse(c, fiber.StatusServiceUnavailable, "not_sent", "Your report could not be sent. Try again later")
	default:
		log.Error("Failed to handle an abuse report", "error", err)
		return refuse(c, fiber.StatusInternalServerError, "failed", "Your report could not be sent. Try again later")
	}
}

func refuse(c *fiber.Ctx, status int, code, message string) error {
	return c.Status(status).JSON(fiber.Map{"error": message, "code": code})
}
