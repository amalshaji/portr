// Package handover lets the owner of a hosted team give it to another member.
package handover

import (
	"errors"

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
	handovers *services.HandoverService
	keyID     string
}

func NewHandler(db *gorm.DB, cfg *serverConfig.AdminConfig, subscriptions *services.SubscriptionService) *Handler {
	return &Handler{
		handovers: services.NewHandoverService(db, services.NewMailer(cfg), cfg.DomainAddress(), subscriptions),
		keyID:     cfg.Razorpay.KeyID,
	}
}

// Get returns the open request to the admins and to the member who is asked.
func (h *Handler) Get(c *fiber.Ctx) error {
	member := middleware.GetCurrentTeamUser(c)
	handover, err := h.handovers.Find(c.UserContext(), member.TeamID)
	if err != nil {
		return handoverError(c, err)
	}
	if handover == nil || handover.TeamUserID != member.ID && !member.IsAdmin() {
		return c.JSON(fiber.Map{"request": nil})
	}
	needsPayment, err := h.handovers.NeedsPayment(c.UserContext(), member.TeamID)
	if err != nil {
		return handoverError(c, err)
	}
	response := responseFor(handover)
	response["for_me"] = handover.TeamUserID == member.ID
	response["needs_payment"] = needsPayment
	return c.JSON(fiber.Map{"request": response})
}

func responseFor(handover *models.TeamHandover) fiber.Map {
	return fiber.Map{
		"member_id":  handover.TeamUserID,
		"email":      handover.TeamUser.User.Email,
		"expires_at": handover.ExpiresAt.UTC(),
	}
}

func (h *Handler) Request(c *fiber.Ctx) error {
	var input struct {
		MemberID uint `json:"member_id"`
	}
	if err := c.BodyParser(&input); err != nil {
		return codeError(c, fiber.StatusBadRequest, "invalid_input", "Invalid input")
	}
	handover, err := h.handovers.Request(c.UserContext(), middleware.GetCurrentTeamUser(c), input.MemberID)
	if err != nil {
		return handoverError(c, err)
	}
	return c.Status(fiber.StatusCreated).JSON(responseFor(handover))
}

// Cancel is for the owner, and for the asked member to refuse.
func (h *Handler) Cancel(c *fiber.Ctx) error {
	if err := h.handovers.Cancel(c.UserContext(), middleware.GetCurrentTeamUser(c)); err != nil {
		return handoverError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// Accept either makes the member the owner, or returns what the payment window
// needs. In that case they become the owner once Razorpay confirms it.
func (h *Handler) Accept(c *fiber.Ctx) error {
	member := middleware.GetCurrentTeamUser(c)
	started, err := h.handovers.Accept(c.UserContext(), member)
	if err != nil {
		return handoverError(c, err)
	}
	if started == nil {
		return c.JSON(fiber.Map{"accepted": true})
	}
	return c.JSON(fiber.Map{"accepted": false, "key_id": h.keyID, "subscription_id": started.ID, "starts_at": started.StartsAt})
}

func handoverError(c *fiber.Ctx, err error) error {
	var limited *services.RateLimitError
	var refusal *teamrules.Refusal
	switch {
	case errors.As(err, &refusal):
		return codeError(c, fiber.StatusForbidden, refusal.Code, refusal.Message)
	case errors.As(err, &limited):
		message := middleware.TooManyRequests(c, limited.Wait)
		return c.JSON(fiber.Map{"code": "rate_limited", "message": message})
	case errors.Is(err, services.ErrOwnerRequired):
		return codeError(c, fiber.StatusForbidden, "owner_required", "Only the owner can hand over the team")
	case errors.Is(err, services.ErrMemberNotFound):
		return codeError(c, fiber.StatusNotFound, "member_missing", "This person is not in the team")
	case errors.Is(err, services.ErrAlreadyOwner):
		return codeError(c, fiber.StatusConflict, "already_owner", "This person already owns the team")
	case errors.Is(err, services.ErrHandoverExists):
		return codeError(c, fiber.StatusConflict, "already_requested", "Someone was already asked to become the owner. Cancel that request first")
	case errors.Is(err, services.ErrHandoverNotFound):
		return codeError(c, fiber.StatusNotFound, "request_gone", "This request no longer works. It was accepted or cancelled, or it expired")
	case errors.Is(err, services.ErrHandoverPaid), errors.Is(err, services.ErrAlreadySubscribed):
		return codeError(c, fiber.StatusConflict, "payment_pending", "A payment is being confirmed. Try again in a few minutes")
	case errors.Is(err, services.ErrRenewingNow):
		return codeError(c, fiber.StatusConflict, "renewing", "The team's plan renews within the hour. Accept after that")
	case errors.Is(err, services.ErrOwnsSuspendedTeam):
		return codeError(c, fiber.StatusForbidden, "team_suspended", "You own a suspended team, so you can't take over another one")
	case errors.Is(err, services.ErrEmailNotSent):
		return codeError(c, fiber.StatusBadGateway, "email_not_sent", "The email could not be sent. Try again in a moment")
	default:
		log.Error("Failed to hand over a team", "error", err)
		return codeError(c, fiber.StatusServiceUnavailable, "unavailable", "Service unavailable, please try again later")
	}
}

func codeError(c *fiber.Ctx, status int, code, message string) error {
	return c.Status(status).JSON(fiber.Map{"code": code, "message": message})
}
