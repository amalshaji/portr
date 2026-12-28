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
		"3 reserved subdomains",
		"10 GB of data a month",
	}},
	{ID: "team", Name: "Team", Amount: 49900, Features: []string{
		"Up to 10 people, one flat price",
		"20 HTTP or WebSocket tunnels at once",
		"5 TCP tunnels at once",
		"20 reserved subdomains",
		"50 GB of data a month, shared",
		"Roles, invites and a shared client template",
	}},
}

type Handler struct {
	razorpay *services.RazorpayService
	limit    *middleware.RequestLimit
}

func NewHandler(cfg *serverConfig.AdminConfig) *Handler {
	return &Handler{
		razorpay: services.NewRazorpayService(cfg.Razorpay.APIURL, cfg.Razorpay.KeyID, cfg.Razorpay.KeySecret),
		limit: middleware.NewRequestLimit(cfg.ClientIPHeader,
			ratelimit.Rule{Burst: 10, Every: 30 * time.Second},
			ratelimit.Rule{Burst: 50, Every: 5 * time.Second}),
	}
}

type createOrderInput struct {
	Plan string `json:"plan"`
}

type verifyPaymentInput struct {
	OrderID   string `json:"razorpay_order_id"`
	PaymentID string `json:"razorpay_payment_id"`
	Signature string `json:"razorpay_signature"`
}

// RequireOwner runs after RequireTeamUser. Only the owner handles payments.
func (h *Handler) RequireOwner(c *fiber.Ctx) error {
	if member := middleware.GetCurrentTeamUser(c); member == nil || !member.IsOwner() {
		return fail(c, fiber.StatusForbidden, "Only the team owner can manage payments")
	}
	return c.Next()
}

func (h *Handler) ListPlans(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{"currency": currency, "plans": plans})
}

func (h *Handler) CreateOrder(c *fiber.Ctx) error {
	member := middleware.GetCurrentTeamUser(c)
	if wait, ok := h.limit.AllowNetwork(c); !ok {
		return c.JSON(fiber.Map{"error": middleware.TooManyRequests(c, wait)})
	}
	if wait, ok := h.limit.AllowPerson(member.ID); !ok {
		return c.JSON(fiber.Map{"error": middleware.TooManyRequests(c, wait)})
	}

	var input createOrderInput
	if err := c.BodyParser(&input); err != nil {
		return fail(c, fiber.StatusBadRequest, "Invalid input")
	}
	chosen := findPlan(input.Plan)
	if chosen == nil {
		return fail(c, fiber.StatusBadRequest, "Choose a plan")
	}

	order, err := h.razorpay.CreateOrder(c.UserContext(), services.RazorpayOrderInput{
		Amount:   chosen.Amount,
		Currency: currency,
		Receipt:  fmt.Sprintf("team-%d-%d", member.TeamID, time.Now().Unix()),
		Notes:    map[string]string{"team": member.Team.Slug, "plan": chosen.ID},
	})
	switch {
	case errors.Is(err, services.ErrRazorpayAuth):
		log.Error("Razorpay refused the API keys")
		return fail(c, fiber.StatusUnauthorized, "Payments are not set up correctly on this server")
	case errors.Is(err, services.ErrOrderAmount):
		return fail(c, fiber.StatusBadRequest, "This amount is too small to pay online")
	case err != nil:
		log.Error("Failed to create a Razorpay order", "team_id", member.TeamID, "error", err)
		return fail(c, fiber.StatusInternalServerError, "Could not start the payment. Try again.")
	}

	return c.JSON(fiber.Map{
		"key_id":   h.razorpay.KeyID(),
		"order_id": order.ID,
		"amount":   order.Amount,
		"currency": order.Currency,
	})
}

// VerifyPayment only confirms that the payment is genuine. It does not turn a
// plan on: that comes with plans and Razorpay's own payment messages.
func (h *Handler) VerifyPayment(c *fiber.Ctx) error {
	var input verifyPaymentInput
	if err := c.BodyParser(&input); err != nil {
		return fail(c, fiber.StatusBadRequest, "Invalid input")
	}
	if input.OrderID == "" || input.PaymentID == "" || input.Signature == "" {
		return fail(c, fiber.StatusBadRequest, "The payment details are incomplete")
	}
	if !h.razorpay.VerifyPayment(input.OrderID, input.PaymentID, input.Signature) {
		member := middleware.GetCurrentTeamUser(c)
		log.Warn("Refused a payment with a wrong signature", "team_id", member.TeamID, "order_id", input.OrderID)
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
