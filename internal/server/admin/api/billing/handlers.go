package billing

import (
	"errors"
	"fmt"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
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

func planFor(p models.Plan) plan {
	people, data, extra := "One person", fmt.Sprintf("%d GB of data a month", p.MaxDataGB), []string(nil)
	if p.MaxPeople > 1 {
		people = fmt.Sprintf("Up to %d people, one flat price", p.MaxPeople)
		data += ", shared"
		extra = []string{"Roles, invites and a shared client template"}
	}
	features := []string{
		people,
		count(p.MaxHTTPTunnels, "HTTP or WebSocket tunnel") + " at once",
		count(p.MaxTCPTunnels, "TCP tunnel") + " at once",
		"Reserved subdomains",
		count(p.MaxCustomDomains, "custom domain"),
		data,
	}
	return plan{ID: p.ID, Name: p.Name, Amount: p.MonthlyPrice, Features: append(features, extra...)}
}

func count(number int, thing string) string {
	if number != 1 {
		thing += "s"
	}
	return fmt.Sprintf("%d %s", number, thing)
}

type Handler struct {
	db       *gorm.DB
	razorpay *services.RazorpayService
	limit    *middleware.RequestLimit
}

func NewHandler(db *gorm.DB, cfg *serverConfig.AdminConfig) *Handler {
	return &Handler{
		db:       db,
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
	var stored []models.Plan
	if err := h.db.WithContext(c.UserContext()).Order("monthly_price").Find(&stored).Error; err != nil {
		log.Error("Failed to load plans", "error", err)
		return fail(c, fiber.StatusServiceUnavailable, "Service unavailable, please try again later")
	}
	plans := make([]plan, len(stored))
	for i := range stored {
		plans[i] = planFor(stored[i])
	}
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
	// The server owns the prices: the browser only says which plan it wants.
	var chosen models.Plan
	err := h.db.WithContext(c.UserContext()).First(&chosen, "id = ?", input.Plan).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fail(c, fiber.StatusBadRequest, "Choose a plan")
	}
	if err != nil {
		log.Error("Failed to load a plan", "plan", input.Plan, "error", err)
		return fail(c, fiber.StatusServiceUnavailable, "Service unavailable, please try again later")
	}

	order, err := h.razorpay.CreateOrder(c.UserContext(), services.RazorpayOrderInput{
		Amount:   chosen.MonthlyPrice,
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

func fail(c *fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(fiber.Map{"error": message})
}
