package billing

import (
	"errors"

	"github.com/amalshaji/portr/internal/server/admin/services"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// MessageHandler receives the messages that Razorpay sends about payments.
type MessageHandler struct {
	messages *services.PaymentMessageService
}

func NewMessageHandler(db *gorm.DB, secret string, subscriptions *services.SubscriptionService) *MessageHandler {
	return &MessageHandler{messages: services.NewPaymentMessageService(db, secret, subscriptions.Settle)}
}

// Receive has no signed-in user. The signature shows who sent the message.
func (h *MessageHandler) Receive(c *fiber.Ctx) error {
	err := h.messages.Handle(c.UserContext(), c.Body(), c.Get("X-Razorpay-Signature"))
	switch {
	case errors.Is(err, services.ErrPaymentSignature):
		log.Warn("Refused a payment message with a wrong signature")
		return fail(c, fiber.StatusBadRequest, "Wrong signature")
	case err != nil:
		log.Error("Failed to handle a payment message", "alert", "payments", "error", err)
		return fail(c, fiber.StatusServiceUnavailable, "Try again later")
	}
	return c.SendStatus(fiber.StatusNoContent)
}
