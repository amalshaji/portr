// Package tunnelaccess serves the team's rules for opening tunnels.
package tunnelaccess

import (
	"errors"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/services"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type Handler struct {
	db *gorm.DB
}

func NewHandler(db *gorm.DB) *Handler {
	return &Handler{db: db}
}

type settings struct {
	TCPAccess string `json:"tcp_access"`
}

func (h *Handler) Get(c *fiber.Ctx) error {
	return c.JSON(settings{TCPAccess: middleware.GetCurrentTeamUser(c).Team.TCPAccess})
}

func (h *Handler) Update(c *fiber.Ctx) error {
	var input settings
	if err := c.BodyParser(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input", "code": "invalid_input"})
	}
	member := middleware.GetCurrentTeamUser(c)
	err := services.SetTCPAccess(c.UserContext(), h.db, member.TeamID, input.TCPAccess)
	if errors.Is(err, services.ErrInvalidTCPAccess) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Choose everyone or admins", "code": "invalid_tcp_access"})
	}
	if err != nil {
		log.Error("Failed to change who can open TCP tunnels", "team_id", member.TeamID, "error", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save"})
	}
	log.Info("Changed who can open TCP tunnels", "team_id", member.TeamID, "user_id", member.UserID, "tcp_access", input.TCPAccess)
	return c.JSON(input)
}
