package billing

import (
	"errors"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/services"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
)

// GetSubscription tells the owner what is paid and what happens next.
func (h *Handler) GetSubscription(c *fiber.Ctx) error {
	member := middleware.GetCurrentTeamUser(c)
	state, err := h.subscriptions.State(c.UserContext(), member.TeamID)
	if err != nil {
		log.Error("Failed to load a subscription", "team_id", member.TeamID, "error", err)
		return fail(c, fiber.StatusServiceUnavailable, "Service unavailable, please try again later")
	}
	return c.JSON(state)
}

// Cancel ends the payments. The plan runs until the end of the paid time.
func (h *Handler) Cancel(c *fiber.Ctx) error {
	member := middleware.GetCurrentTeamUser(c)
	if wait, ok := h.limit.AllowPerson(member.ID); !ok {
		return c.JSON(fiber.Map{"error": middleware.TooManyRequests(c, wait)})
	}
	err := h.subscriptions.Cancel(c.UserContext(), member.TeamID)
	if errors.Is(err, services.ErrNoSubscription) {
		return fail(c, fiber.StatusConflict, "Your team has no payments to cancel.")
	}
	if err != nil {
		log.Error("Failed to cancel a subscription", "team_id", member.TeamID, "error", err)
		return fail(c, fiber.StatusServiceUnavailable, "Could not cancel the payments. Try again in a few minutes.")
	}
	log.Info("Cancelled a team's payments", "team_id", member.TeamID, "user_id", member.UserID)
	return h.GetSubscription(c)
}

// Refund lets staff give a payment back.
func (h *Handler) Refund(c *fiber.Ctx) error {
	var input struct {
		PaymentID string `json:"payment_id"`
	}
	if err := c.BodyParser(&input); err != nil || input.PaymentID == "" {
		return fail(c, fiber.StatusBadRequest, "Give the payment's id from Razorpay, such as pay_123")
	}
	invoice, err := h.subscriptions.Refund(c.UserContext(), input.PaymentID)
	if errors.Is(err, services.ErrPaymentNotFound) {
		return fail(c, fiber.StatusNotFound, "Portr has no payment with this id")
	}
	if err != nil {
		log.Error("Failed to refund a payment", "payment", input.PaymentID, "error", err)
		return fail(c, fiber.StatusServiceUnavailable, "The payment could not be refunded. The server's log says why")
	}
	log.Info("Refunded a payment", "payment", input.PaymentID, "team_id", invoice.TeamID, "user_id", middleware.GetCurrentUser(c).ID)
	return c.JSON(fiber.Map{
		"payment_id": invoice.RazorpayPaymentID, "team_id": invoice.TeamID, "amount": invoice.Amount, "currency": invoice.Currency,
		"refunded_at": invoice.RefundedAt.UTC().Format(time.RFC3339),
	})
}
