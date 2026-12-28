package billing

import (
	"errors"
	"fmt"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

const currency = "INR"

type plan struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Features []string `json:"features"`
	// Amount is the monthly price in paise.
	Amount int `json:"amount"`
}

// The server owns the prices: the browser only says which plan it wants.
var plans = []plan{
	{ID: "solo", Name: "Solo", Amount: 9900, Features: []string{
		"One person",
		"3 HTTP or WebSocket tunnels at once",
		"1 TCP tunnel at once",
		"Reserved subdomains",
		"10 GB of data a month",
	}},
	{ID: "team", Name: "Team", Amount: 49900, Features: []string{
		"Up to 10 people, one flat price",
		"20 HTTP or WebSocket tunnels at once",
		"5 TCP tunnels at once",
		"Reserved subdomains",
		"50 GB of data a month, shared",
		"Roles, invites and a shared client template",
	}},
}

type Handler struct {
	razorpay      *services.RazorpayService
	subscriptions *services.SubscriptionService
	limit         *middleware.RequestLimit
}

func NewHandler(db *gorm.DB, cfg *serverConfig.AdminConfig) *Handler {
	razorpay := services.NewRazorpayService(cfg.Razorpay.APIURL, cfg.Razorpay.KeyID, cfg.Razorpay.KeySecret)
	return &Handler{
		razorpay:      razorpay,
		subscriptions: services.NewSubscriptionService(db, razorpay),
		limit: middleware.NewRequestLimit(cfg.ClientIPHeader,
			ratelimit.Rule{Burst: 10, Every: 30 * time.Second},
			ratelimit.Rule{Burst: 50, Every: 5 * time.Second}),
	}
}

type subscribeInput struct {
	Plan string `json:"plan"`
}

type verifyPaymentInput struct {
	SubscriptionID string `json:"razorpay_subscription_id"`
	PaymentID      string `json:"razorpay_payment_id"`
	Signature      string `json:"razorpay_signature"`
}

// RequireOwner runs after RequireTeamUser. Only the owner handles payments.
func (h *Handler) RequireOwner(c *fiber.Ctx) error {
	if member := middleware.GetCurrentTeamUser(c); member == nil || !member.IsOwner() {
		return fail(c, fiber.StatusForbidden, "Only the team owner can manage payments")
	}
	return c.Next()
}

// ListPlans also says which plan the team has paid for, if any.
func (h *Handler) ListPlans(c *fiber.Ctx) error {
	member := middleware.GetCurrentTeamUser(c)
	paid, err := h.subscriptions.Paid(c.UserContext(), member.TeamID)
	if err != nil {
		log.Error("Failed to load a team's plan", "team_id", member.TeamID, "error", err)
		return fail(c, fiber.StatusInternalServerError, "Could not load your plan. Try again.")
	}
	current := ""
	if paid != nil {
		current = paid.Plan
	}
	return c.JSON(fiber.Map{"currency": currency, "plans": plans, "current_plan": current})
}

// Subscribe prepares a monthly subscription for the payment window. Nothing is
// charged until the owner pays there.
func (h *Handler) Subscribe(c *fiber.Ctx) error {
	member := middleware.GetCurrentTeamUser(c)
	if wait, ok := h.limit.AllowNetwork(c); !ok {
		return c.JSON(fiber.Map{"error": middleware.TooManyRequests(c, wait)})
	}
	if wait, ok := h.limit.AllowPerson(member.ID); !ok {
		return c.JSON(fiber.Map{"error": middleware.TooManyRequests(c, wait)})
	}

	var input subscribeInput
	if err := c.BodyParser(&input); err != nil {
		return fail(c, fiber.StatusBadRequest, "Invalid input")
	}
	chosen := findPlan(input.Plan)
	if chosen == nil {
		return fail(c, fiber.StatusBadRequest, "Choose a plan")
	}

	id, err := h.subscriptions.Start(c.UserContext(), member.TeamID, services.PlanPrice{
		ID: chosen.ID, Name: chosen.Name, Amount: chosen.Amount, Currency: currency,
	})
	var tooMany services.SoloTooManyPeopleError
	switch {
	case errors.Is(err, services.ErrAlreadySubscribed):
		return fail(c, fiber.StatusConflict, "Your team already has a plan, or a payment for one is being confirmed.")
	case errors.As(err, &tooMany):
		people := "person or invite"
		if tooMany.Extra > 1 {
			people = "people and invites"
		}
		return fail(c, fiber.StatusConflict, fmt.Sprintf("To choose Solo, first remove %d %s.", tooMany.Extra, people))
	case errors.Is(err, services.ErrRazorpayAuth):
		log.Error("Razorpay refused the API keys")
		return fail(c, fiber.StatusInternalServerError, "Payments are not set up correctly on this server")
	case err != nil:
		log.Error("Failed to start a subscription", "team_id", member.TeamID, "error", err)
		return fail(c, fiber.StatusInternalServerError, "Could not start the payment. Try again.")
	}
	return c.JSON(fiber.Map{"key_id": h.razorpay.KeyID(), "subscription_id": id})
}

// VerifyPayment only confirms that the payment is genuine. The plan starts when
// Razorpay's own message says that the money was taken.
func (h *Handler) VerifyPayment(c *fiber.Ctx) error {
	var input verifyPaymentInput
	if err := c.BodyParser(&input); err != nil {
		return fail(c, fiber.StatusBadRequest, "Invalid input")
	}
	if input.SubscriptionID == "" || input.PaymentID == "" || input.Signature == "" {
		return fail(c, fiber.StatusBadRequest, "The payment details are incomplete")
	}
	member := middleware.GetCurrentTeamUser(c)
	genuine, err := h.subscriptions.VerifyPayment(c.UserContext(), member.TeamID, input.SubscriptionID, input.PaymentID, input.Signature)
	if err != nil {
		log.Error("Failed to verify a payment", "team_id", member.TeamID, "error", err)
		return fail(c, fiber.StatusInternalServerError, "Could not check the payment. Refresh this page in a minute.")
	}
	if !genuine {
		log.Warn("Refused a payment with a wrong signature", "team_id", member.TeamID, "subscription", input.SubscriptionID)
		return fail(c, fiber.StatusBadRequest, "This payment could not be verified")
	}
	return c.JSON(fiber.Map{"verified": true})
}

func findPlan(id string) *plan {
	for i := range plans {
		if plans[i].ID == id {
			return &plans[i]
		}
	}
	return nil
}

func fail(c *fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(fiber.Map{"error": message})
}
