// Package usage shows teams what their tunnels carried.
package usage

import (
	"errors"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/usage"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type Handler struct {
	db   *gorm.DB
	zone *time.Location
}

func NewHandler(db *gorm.DB, cfg *serverConfig.AdminConfig) *Handler {
	return &Handler{db: db, zone: usage.Zone(cfg.Hosted)}
}

// Get reports the numbers of the member's team. ?type=tcp is for TCP tunnels,
// which have no address of their own.
func (h *Handler) Get(c *fiber.Ctx) error {
	query := usage.Query{
		TeamID: middleware.GetCurrentTeamUser(c).TeamID,
		Range:  c.Query("range", "7d"),
		Group:  c.Query("group", "time"),
	}
	switch address, kind := strings.ToLower(c.Query("address")), c.Query("type"); {
	case kind == "tcp" && address == "":
		tcp := models.UsageTCP
		query.Address = &tcp
	case kind != "":
		return fail(c, fiber.StatusBadRequest, "invalid_filter", "Filter by address, or by type=tcp")
	case address != "":
		query.Address = &address
	}

	report, err := usage.Read(c.UserContext(), h.db, h.zone, query)
	switch {
	case errors.Is(err, usage.ErrRange):
		return fail(c, fiber.StatusBadRequest, "invalid_range", "Range must be 24h, 7d or 30d")
	case errors.Is(err, usage.ErrGroup):
		return fail(c, fiber.StatusBadRequest, "invalid_group", "Group must be time, address or person")
	case err != nil:
		log.Error("Failed to read traffic counts", "error", err)
		return fail(c, fiber.StatusServiceUnavailable, "unavailable", "Service unavailable, please try again later")
	}
	return c.JSON(report)
}

func fail(c *fiber.Ctx, status int, code, message string) error {
	return c.Status(status).JSON(fiber.Map{"code": code, "message": message})
}
