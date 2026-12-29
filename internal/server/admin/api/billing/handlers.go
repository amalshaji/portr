package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

const currency = services.Currency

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
		"Reserved subdomains, no plan limit",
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
	db            *gorm.DB
	keyID         string
	testMode      bool
	subscriptions *services.SubscriptionService
	limit         *middleware.RequestLimit
}

func NewHandler(db *gorm.DB, cfg *serverConfig.AdminConfig, subscriptions *services.SubscriptionService) *Handler {
	return &Handler{
		db:            db,
		keyID:         cfg.Razorpay.KeyID,
		testMode:      cfg.Razorpay.TestMode(),
		subscriptions: subscriptions,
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

// ListPlans also says which plan the team pays for and which one it got from
// staff, if any.
func (h *Handler) ListPlans(c *fiber.Ctx) error {
	member := middleware.GetCurrentTeamUser(c)
	var stored []models.Plan
	err := h.db.WithContext(c.UserContext()).Order("monthly_price").Find(&stored).Error
	paid, given := "", ""
	if err == nil {
		paid, given, err = h.currentPlan(c.UserContext(), member.TeamID)
	}
	if err != nil {
		log.Error("Failed to load plans", "team_id", member.TeamID, "error", err)
		return fail(c, fiber.StatusServiceUnavailable, "Service unavailable, please try again later")
	}
	plans := make([]plan, len(stored))
	for i := range stored {
		plans[i] = planFor(stored[i])
	}
	return c.JSON(fiber.Map{"currency": currency, "plans": plans, "current_plan": paid, "given_plan": given, "test_mode": h.testMode})
}

// currentPlan returns the plan the team pays for, also while a late renewal is
// being collected, and the plan from staff when that one is in force.
func (h *Handler) currentPlan(ctx context.Context, teamID uint) (paid, given string, err error) {
	subscription, err := h.subscriptions.Paid(ctx, teamID)
	if err != nil {
		return "", "", err
	}
	if subscription != nil {
		paid = subscription.Plan
	}
	rules, err := teamrules.Load(ctx, h.db, []uint{teamID})
	if err != nil {
		return "", "", err
	}
	if rule := rules[teamID]; rule.PlanGiven {
		given = rule.Plan
	} else if paid == "" {
		paid = rule.Plan
	}
	return paid, given, nil
}

// Subscribe prepares a monthly subscription for the payment window, also for
// changing plans and for paying again after a failed payment. Nothing is charged
// until the owner approves it there. With starts_at the first charge is later.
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

	started, err := h.subscriptions.Start(c.UserContext(), member.TeamID, services.PlanPrice{
		ID: chosen.ID, Name: chosen.Name, Amount: chosen.MonthlyPrice, Currency: currency,
	})
	var tooMany services.SoloTooManyPeopleError
	switch {
	case errors.Is(err, teamrules.ErrSuspended):
		return fail(c, fiber.StatusForbidden, teamrules.ErrSuspended.Message)
	case errors.Is(err, services.ErrRenewingNow):
		return fail(c, fiber.StatusConflict, "Your plan renews within the hour. Change it after that.")
	case errors.Is(err, services.ErrAlreadySubscribed):
		return fail(c, fiber.StatusConflict, "Your team already has this plan, or a payment for one is being confirmed.")
	case errors.As(err, &tooMany):
		people := "person or invite"
		if tooMany.Extra > 1 {
			people = "people and invites"
		}
		return fail(c, fiber.StatusConflict, fmt.Sprintf("To choose Solo, first remove %d %s.", tooMany.Extra, people))
	case errors.Is(err, services.ErrRazorpayAuth):
		log.Error("Razorpay refused the API keys", "alert", "payments")
		return fail(c, fiber.StatusInternalServerError, "Payments are not set up correctly on this server")
	case err != nil:
		log.Error("Failed to start a subscription", "team_id", member.TeamID, "error", err)
		return fail(c, fiber.StatusInternalServerError, "Could not start the payment. Try again.")
	}
	return c.JSON(fiber.Map{"key_id": h.keyID, "subscription_id": started.ID, "starts_at": started.StartsAt})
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

func fail(c *fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(fiber.Map{"error": message})
}
