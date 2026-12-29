package billing

import (
	"context"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/middleware"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"github.com/charmbracelet/log"
	"github.com/gofiber/fiber/v2"
)

// maxInvoices is ten years of monthly payments.
const maxInvoices = 120

// limitUse compares what a team uses with what its plan allows.
type limitUse struct {
	Used  int64 `json:"used"`
	Limit int64 `json:"limit"`
}

type teamUsage struct {
	// Data is in bytes and starts again at DataResetsAt.
	Data          limitUse  `json:"data"`
	DataResetsAt  time.Time `json:"data_resets_at"`
	HTTPTunnels   limitUse  `json:"http_tunnels"`
	TCPTunnels    limitUse  `json:"tcp_tunnels"`
	CustomDomains limitUse  `json:"custom_domains"`
	// People includes open invites, because those hold a place.
	People limitUse `json:"people"`
}

type invoiceView struct {
	ID         string     `json:"id"`
	Plan       string     `json:"plan"`
	Amount     int64      `json:"amount"`
	Method     string     `json:"method"`
	PaidAt     time.Time  `json:"paid_at"`
	RefundedAt *time.Time `json:"refunded_at"`
}

// Overview has the team's usage, which is null without a plan, and its payments
// with the newest first.
func (h *Handler) Overview(c *fiber.Ctx) error {
	member := middleware.GetCurrentTeamUser(c)
	used, err := h.usage(c.UserContext(), member.TeamID)
	var invoices []models.Invoice
	if err == nil {
		err = h.db.WithContext(c.UserContext()).Where("team_id = ?", member.TeamID).
			Order("paid_at DESC, id DESC").Limit(maxInvoices).Find(&invoices).Error
	}
	if err != nil {
		log.Error("Failed to load a billing overview", "team_id", member.TeamID, "error", err)
		return fail(c, fiber.StatusServiceUnavailable, "Service unavailable, please try again later")
	}
	views := make([]invoiceView, len(invoices))
	for i, invoice := range invoices {
		views[i] = invoiceView{ID: invoice.RazorpayPaymentID, Plan: invoice.Plan, Amount: invoice.Amount, Method: invoice.Method, PaidAt: invoice.PaidAt, RefundedAt: invoice.RefundedAt}
	}
	return c.JSON(fiber.Map{"usage": used, "invoices": views})
}

func (h *Handler) usage(ctx context.Context, teamID uint) (*teamUsage, error) {
	rules, err := teamrules.LoadOne(ctx, h.db, teamID)
	if err != nil || rules.Data == nil {
		return nil, err
	}
	used := &teamUsage{
		Data:          limitUse{Used: rules.Data.Used, Limit: rules.Data.Limit},
		DataResetsAt:  rules.Data.End,
		HTTPTunnels:   limitUse{Limit: int64(rules.Limits.MaxHTTPTunnels)},
		TCPTunnels:    limitUse{Limit: int64(rules.Limits.MaxTCPTunnels)},
		CustomDomains: limitUse{Limit: int64(rules.Limits.MaxCustomDomains)},
		People:        limitUse{Limit: int64(rules.Limits.MaxPeople)},
	}
	db := h.db.WithContext(ctx)
	open := func(kind string) (total int64, err error) {
		err = db.Model(&models.Connection{}).Where("team_id = ? AND type = ? AND status = ?", teamID, kind, models.ConnectionStatusActive).Count(&total).Error
		return total, err
	}
	if used.HTTPTunnels.Used, err = open(models.ConnectionTypeHTTP); err != nil {
		return nil, err
	}
	if used.TCPTunnels.Used, err = open(models.ConnectionTypeTCP); err != nil {
		return nil, err
	}
	if err := db.Model(&models.CustomDomain{}).Where("team_id = ?", teamID).Count(&used.CustomDomains.Used).Error; err != nil {
		return nil, err
	}
	var members, invites int64
	if err := db.Model(&models.TeamUser{}).Where("team_id = ?", teamID).Count(&members).Error; err != nil {
		return nil, err
	}
	if err := db.Model(&models.TeamInvite{}).Where("team_id = ? AND expires_at > ?", teamID, time.Now().UTC()).Count(&invites).Error; err != nil {
		return nil, err
	}
	used.People.Used = members + invites
	return used, nil
}
