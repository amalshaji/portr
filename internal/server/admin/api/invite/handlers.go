// Package invite serves emailed team invites, which hosted servers use to add
// people.
package invite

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
	invites *services.InviteService
}

func NewHandler(db *gorm.DB, cfg *serverConfig.AdminConfig) *Handler {
	return &Handler{invites: services.NewInviteService(db, services.NewMailer(cfg), cfg.DomainAddress())}
}

type inviteResponse struct {
	ID        uint      `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	InvitedBy string    `json:"invited_by"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Expired   bool      `json:"expired"`
}

func responseFor(invite *models.TeamInvite) inviteResponse {
	return inviteResponse{
		ID:        invite.ID,
		Email:     invite.Email,
		Role:      invite.Role,
		InvitedBy: inviterEmail(invite),
		CreatedAt: invite.CreatedAt.UTC(),
		ExpiresAt: invite.ExpiresAt.UTC(),
		Expired:   invite.IsExpired(),
	}
}

func inviterEmail(invite *models.TeamInvite) string {
	if invite.InvitedBy == nil {
		return ""
	}
	return invite.InvitedBy.Email
}

func (h *Handler) List(c *fiber.Ctx) error {
	invites, err := h.invites.List(c.UserContext(), middleware.GetCurrentTeamUser(c).TeamID)
	if err != nil {
		return inviteError(c, err)
	}
	items := make([]inviteResponse, 0, len(invites))
	for i := range invites {
		items = append(items, responseFor(&invites[i]))
	}
	return c.JSON(fiber.Map{"count": len(items), "data": items})
}

func (h *Handler) Create(c *fiber.Ctx) error {
	var input struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := c.BodyParser(&input); err != nil {
		return codeError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	invite, err := h.invites.Create(c.UserContext(), middleware.GetCurrentTeamUser(c), input.Email, input.Role)
	if err != nil {
		return inviteError(c, err)
	}
	return c.Status(fiber.StatusCreated).JSON(responseFor(invite))
}

func (h *Handler) Resend(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return inviteError(c, services.ErrInviteNotFound)
	}
	invite, err := h.invites.Resend(c.UserContext(), middleware.GetCurrentTeamUser(c), uint(id))
	if err != nil {
		return inviteError(c, err)
	}
	return c.JSON(responseFor(invite))
}

func (h *Handler) Cancel(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return inviteError(c, services.ErrInviteNotFound)
	}
	if err := h.invites.Cancel(c.UserContext(), middleware.GetCurrentTeamUser(c).TeamID, uint(id)); err != nil {
		return inviteError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// The token comes in the body, so that it stays out of access logs.
type linkInput struct {
	Token string `json:"token"`
}

// Show describes the invite behind a link, before or after signing in.
func (h *Handler) Show(c *fiber.Ctx) error {
	var input linkInput
	if err := c.BodyParser(&input); err != nil {
		return codeError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	invite, err := h.invites.Find(c.UserContext(), input.Token)
	if err != nil {
		return inviteError(c, err)
	}
	response := fiber.Map{
		"team_name":    invite.Team.Name,
		"email":        invite.Email,
		"role":         invite.Role,
		"invited_by":   inviterEmail(invite),
		"expires_at":   invite.ExpiresAt.UTC(),
		"signed_in_as": nil,
	}
	if user := middleware.GetCurrentUser(c); user != nil {
		response["signed_in_as"] = user.Email
	}
	return c.JSON(response)
}

func (h *Handler) Accept(c *fiber.Ctx) error {
	var input linkInput
	if err := c.BodyParser(&input); err != nil {
		return codeError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	team, err := h.invites.Accept(c.UserContext(), input.Token, middleware.GetCurrentUser(c))
	if err != nil {
		return inviteError(c, err)
	}
	return c.JSON(fiber.Map{"redirect_to": "/" + team.Slug + "/overview"})
}

func inviteError(c *fiber.Ctx, err error) error {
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
	case errors.Is(err, services.ErrInvalidEmail):
		return codeError(c, fiber.StatusBadRequest, "invalid_email", "Enter a valid email address")
	case errors.Is(err, services.ErrInvalidRole):
		return codeError(c, fiber.StatusBadRequest, "invalid_role", "Role must be either 'admin' or 'member'")
	case errors.Is(err, services.ErrUserAlreadyInTeam):
		return codeError(c, fiber.StatusConflict, "already_member", "This person is already in the team")
	case errors.Is(err, services.ErrInviteExists):
		return codeError(c, fiber.StatusConflict, "already_invited", "This person already has an invite. You can send it again")
	case errors.Is(err, services.ErrTooManyInvites):
		return codeError(c, fiber.StatusConflict, "too_many_invites", "Your team has too many open invites. Cancel some first")
	case errors.Is(err, services.ErrInviteNotFound):
		return codeError(c, fiber.StatusNotFound, "invite_gone", "This invite no longer works. It was accepted, cancelled or replaced, or it expired")
	case errors.Is(err, services.ErrInviteWrongAccount):
		return codeError(c, fiber.StatusForbidden, "wrong_account", "This invite is for another email address. Sign in with a GitHub or Google account that uses that address")
	case errors.Is(err, services.ErrEmailNotSent):
		return codeError(c, fiber.StatusBadGateway, "email_not_sent", "The email could not be sent. Try again in a moment")
	default:
		log.Error("Failed to handle invite", "error", err)
		return codeError(c, fiber.StatusServiceUnavailable, "unavailable", "Service unavailable, please try again later")
	}
}

func codeError(c *fiber.Ctx, status int, code, message string) error {
	return c.Status(status).JSON(fiber.Map{"code": code, "message": message})
}
