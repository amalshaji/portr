// Package tunnelaccess serves the team's rules for who opens its tunnels, and
// signs visitors in to team-only tunnels.
package tunnelaccess

import (
	"errors"
	"net/url"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/utils"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type Handler struct {
	db     *gorm.DB
	logins *services.TunnelLoginService
	limit  *middleware.RequestLimit
}

func NewHandler(db *gorm.DB, cfg *serverConfig.AdminConfig) *Handler {
	return &Handler{
		db:     db,
		logins: services.NewTunnelLoginService(db, cfg),
		limit: middleware.NewRequestLimit(cfg.ClientIPHeader,
			ratelimit.Rule{Burst: 60, Every: time.Second},
			ratelimit.Rule{Burst: 300, Every: 100 * time.Millisecond}),
	}
}

type settings struct {
	TCPAccess    string `json:"tcp_access"`
	TunnelAccess string `json:"tunnel_access"`
}

func (h *Handler) Get(c *fiber.Ctx) error {
	team := middleware.GetCurrentTeamUser(c).Team
	return c.JSON(settings{TCPAccess: team.TCPAccess, TunnelAccess: team.TunnelAccess})
}

// Update changes the rules that are in the request.
func (h *Handler) Update(c *fiber.Ctx) error {
	var input struct {
		TCPAccess    *string `json:"tcp_access"`
		TunnelAccess *string `json:"tunnel_access"`
	}
	if err := c.BodyParser(&input); err != nil || (input.TCPAccess == nil && input.TunnelAccess == nil) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input", "code": "invalid_input"})
	}
	member := middleware.GetCurrentTeamUser(c)
	now := settings{TCPAccess: member.Team.TCPAccess, TunnelAccess: member.Team.TunnelAccess}
	err := h.db.WithContext(c.UserContext()).Transaction(func(tx *gorm.DB) error {
		if input.TCPAccess != nil {
			now.TCPAccess = *input.TCPAccess
			if err := services.SetTCPAccess(c.UserContext(), tx, member.TeamID, now.TCPAccess); err != nil {
				return err
			}
		}
		if input.TunnelAccess != nil {
			now.TunnelAccess = *input.TunnelAccess
			return services.SetTunnelAccess(c.UserContext(), tx, member.TeamID, now.TunnelAccess)
		}
		return nil
	})
	switch {
	case errors.Is(err, services.ErrInvalidTCPAccess):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Choose everyone or admins", "code": "invalid_tcp_access"})
	case errors.Is(err, services.ErrInvalidTunnelAccess):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Choose public or team", "code": "invalid_tunnel_access"})
	case err != nil:
		log.Error("Failed to change who can open tunnels", "team_id", member.TeamID, "error", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save"})
	}
	log.Info("Changed who can open tunnels", "team_id", member.TeamID, "user_id", member.UserID, "tcp_access", now.TCPAccess, "tunnel_access", now.TunnelAccess)
	return c.JSON(now)
}

// Login is where a team-only tunnel sends its visitors. It sends members of the
// team back, and says no to everyone else.
func (h *Handler) Login(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	user := middleware.GetCurrentUser(c)
	if user == nil {
		return c.Redirect("/?next="+url.QueryEscape(c.OriginalURL()), fiber.StatusFound)
	}
	if wait, ok := h.limit.AllowPerson(user.ID); !ok {
		return notice(c, fiber.StatusTooManyRequests, "Try again in a moment", middleware.TooManyRequests(c, wait))
	}
	address, err := h.logins.Authorize(c.UserContext(), user.ID, c.Query("host"), c.Query("challenge"), c.Query("next"))
	switch {
	case err == nil:
		c.Set(fiber.HeaderReferrerPolicy, "no-referrer")
		return c.Redirect(address, fiber.StatusFound)
	case errors.Is(err, services.ErrTunnelLoginInvalid):
		return notice(c, fiber.StatusBadRequest, "This link does not work", "Open the tunnel's own address instead.")
	case errors.Is(err, services.ErrTunnelNotForYou):
		return notice(c, fiber.StatusForbidden, "You can't open this tunnel",
			"You are signed in as "+user.Email+". Only people in the tunnel's team can open it, while it is running.")
	default:
		log.Error("Failed to sign a visitor in to a tunnel", "user_id", user.ID, "error", err)
		return notice(c, fiber.StatusServiceUnavailable, "Try again in a moment", "Portr could not check who may open this tunnel.")
	}
}

func notice(c *fiber.Ctx, status int, title, message string) error {
	c.Type("html", "utf-8")
	return c.Status(status).SendString(utils.NoticePage(title, message, "/", "Go to the dashboard"))
}

// LoginPath is the dashboard address that Login answers.
const LoginPath = models.TunnelLoginPath
