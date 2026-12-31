package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
)

// Cancel stops all further payments. The team keeps its plan until the end of
// the time it has paid for.
func (s *SubscriptionService) Cancel(ctx context.Context, teamID uint) error {
	defer s.lock(teamID)()
	rows, err := s.open(ctx, teamID)
	if err != nil {
		return err
	}
	approved := slices.ContainsFunc(rows, func(row models.Subscription) bool { return isApproved(row.Status) })
	if err := s.cancelEach(ctx, rows); err != nil {
		return err
	}
	if !approved {
		return ErrNoSubscription
	}
	return nil
}

// Settle cancels the subscriptions that a newer one replaces, and unpaid ones
// that would charge for time that is paid by now. A team that is suspended or
// deleted keeps none. Razorpay may be down, so Settle can run again at any time.
func (s *SubscriptionService) Settle(ctx context.Context, teamID uint) error {
	defer s.lock(teamID)()
	return s.settle(ctx, teamID)
}

// settle needs the team's lock.
func (s *SubscriptionService) settle(ctx context.Context, teamID uint) error {
	db := s.db.WithContext(ctx)
	// An owner can change plans in the moment that staff refund a payment.
	refunded, err := withoutPayment(db, teamID, 0)
	if err != nil {
		return err
	}
	for i := range refunded {
		if err := endPaidTime(db, &refunded[i]); err != nil {
			return err
		}
		if canCharge(&refunded[i]) {
			if err := s.cancel(ctx, &refunded[i]); err != nil {
				return err
			}
		}
	}

	if err := s.endRefusedOwners(ctx, teamID); err != nil {
		return err
	}
	rows, err := s.open(ctx, teamID)
	if err != nil || len(rows) == 0 {
		return err
	}
	var team models.Team
	err = db.Select("id", "suspended_at").First(&team, teamID).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if err != nil || team.SuspendedAt != nil {
		return s.cancelEach(ctx, rows)
	}

	var lastPayment models.Invoice
	if err := db.Where("team_id = ?", teamID).Order("id DESC").Limit(1).Find(&lastPayment).Error; err != nil {
		return err
	}
	var current uint
	for _, row := range rows {
		if isApproved(row.Status) && row.PaidUntil != nil && row.PaidUntil.After(time.Now()) {
			current = row.ID
		}
	}
	var replaced []models.Subscription
	for _, row := range rows {
		outdated := row.Status == "created" && lastPayment.ID != 0 && lastPayment.SubscriptionID != row.ID && lastPayment.CreatedAt.After(row.CreatedAt)
		if outdated || isApproved(row.Status) && row.ID < current {
			replaced = append(replaced, row)
		}
	}
	return s.cancelEach(ctx, replaced)
}

// endRefusedOwners cancels what a member approved to become the owner, after
// they left the team or the request was taken back.
func (s *SubscriptionService) endRefusedOwners(ctx context.Context, teamID uint) error {
	rows, err := s.open(ctx, teamID)
	if err != nil {
		return err
	}
	for i := range rows {
		if rows[i].NewOwnerID == nil || !isApproved(rows[i].Status) {
			continue
		}
		handover, err := findHandover(s.db.WithContext(ctx), teamID)
		if err != nil {
			return err
		}
		if handover != nil && handover.TeamUserID == *rows[i].NewOwnerID {
			continue
		}
		log.Error("Someone who cannot become the owner approved payments, refund what was charged", "team_id", teamID, "subscription", rows[i].RazorpayID)
		if err := s.cancel(ctx, &rows[i]); err != nil {
			return err
		}
	}
	return nil
}

// SettleAll finishes what failed earlier.
func (s *SubscriptionService) SettleAll(ctx context.Context) error {
	var teamIDs []uint
	err := s.db.WithContext(ctx).Model(&models.Subscription{}).
		Joins(`LEFT JOIN "team" ON "team".id = "subscription".team_id`).
		Where(`"subscription".status NOT IN ?`, finalStatuses).
		Group(`"subscription".team_id`).
		Having(`COUNT(*) > 1 OR COUNT("team".suspended_at) > 0 OR COUNT("team".deleted_at) > 0 OR COUNT("team".id) = 0 OR COUNT("subscription".new_owner_id) > 0
			OR EXISTS (SELECT 1 FROM invoice WHERE invoice.team_id = "subscription".team_id AND invoice.refunded_at IS NOT NULL)`).
		Order(`"subscription".team_id`).Pluck(`"subscription".team_id`, &teamIDs).Error
	if err != nil {
		return err
	}
	var failed error
	for _, teamID := range teamIDs {
		if err := s.Settle(ctx, teamID); err != nil {
			failed = errors.Join(failed, fmt.Errorf("team %d: %w", teamID, err))
		}
	}
	return failed
}

func (s *SubscriptionService) cancelEach(ctx context.Context, rows []models.Subscription) error {
	var failed error
	for i := range rows {
		failed = errors.Join(failed, s.cancel(ctx, &rows[i]))
	}
	return failed
}

// cancel ends one subscription at Razorpay, now. Its paid time stays.
func (s *SubscriptionService) cancel(ctx context.Context, row *models.Subscription) error {
	current, err := s.razorpay.GetSubscription(ctx, row.RazorpayID)
	if errors.Is(err, ErrRazorpayNotFound) {
		// Made with other API keys, such as test keys, so these cannot reach it.
		log.Error("Razorpay does not know a subscription that has to end", "alert", "payments", "team_id", row.TeamID, "subscription", row.RazorpayID)
		return s.saveStatus(ctx, row, "cancelled")
	}
	if err == nil && !slices.Contains(finalStatuses, current.Status) {
		current, err = s.razorpay.CancelSubscription(ctx, row.RazorpayID)
	}
	if err != nil {
		return fmt.Errorf("cancel %s: %w", row.RazorpayID, err)
	}
	if !slices.Contains(finalStatuses, current.Status) {
		return fmt.Errorf("razorpay left %s in status %q", row.RazorpayID, current.Status)
	}
	log.Info("Ended a subscription", "team_id", row.TeamID, "subscription", row.RazorpayID, "status", current.Status)
	return s.saveStatus(ctx, row, current.Status)
}

func (s *SubscriptionService) saveStatus(ctx context.Context, row *models.Subscription, status string) error {
	return s.db.WithContext(ctx).Model(&models.Subscription{}).Where("id = ?", row.ID).
		Updates(map[string]any{"status": status, "status_at": time.Now().UTC()}).Error
}

// Payment is what staff check before they refund a payment.
type Payment struct {
	models.Invoice
	// Team may be deleted already.
	Team models.Team
	// EndsPlan is true when the team's plan runs on this payment.
	EndsPlan bool
}

// Payment finds a payment without changing anything.
func (s *SubscriptionService) Payment(ctx context.Context, paymentID string) (*Payment, error) {
	db := s.db.WithContext(ctx)
	var payment Payment
	err := db.Where("razorpay_payment_id = ?", paymentID).First(&payment.Invoice).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrPaymentNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := db.Unscoped().Where("id = ?", payment.TeamID).Limit(1).Find(&payment.Team).Error; err != nil {
		return nil, err
	}
	rows, err := s.runsOn(db, &payment.Invoice)
	if err != nil {
		return nil, err
	}
	payment.EndsPlan = slices.ContainsFunc(rows, func(row models.Subscription) bool {
		return canCharge(&row) || row.PaidUntil != nil && row.PaidUntil.After(time.Now())
	})
	return &payment, nil
}

// Refund gives a whole payment back. If it is the one that the team's plan runs
// on, the plan ends now.
func (s *SubscriptionService) Refund(ctx context.Context, paymentID string) (*models.Invoice, error) {
	db := s.db.WithContext(ctx)
	find := func() (*models.Invoice, error) {
		var invoice models.Invoice
		err := db.Where("razorpay_payment_id = ?", paymentID).First(&invoice).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrPaymentNotFound
		}
		return &invoice, err
	}
	invoice, err := find()
	if err != nil {
		return nil, err
	}
	defer s.lock(invoice.TeamID)()
	if invoice, err = find(); err != nil || invoice.RefundedAt != nil {
		return invoice, err
	}

	ending, err := s.runsOn(db, invoice)
	if err != nil {
		return nil, err
	}
	for i := range ending {
		if canCharge(&ending[i]) {
			if err := s.cancel(ctx, &ending[i]); err != nil {
				return nil, err
			}
		}
	}
	refundID, err := s.razorpay.Refund(ctx, paymentID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	invoice.RefundedAt, invoice.RazorpayRefundID = &now, refundID
	err = db.Transaction(func(tx *gorm.DB) error {
		for i := range ending {
			if err := endPaidTime(tx, &ending[i]); err != nil {
				return err
			}
		}
		return tx.Model(invoice).Select("refunded_at", "razorpay_refund_id").Updates(invoice).Error
	})
	if err != nil {
		return nil, err
	}
	// The refund command runs outside the dashboard server, so the lock does not
	// stop an owner who changes plans meanwhile. The hourly job tries this again.
	if err := s.settle(ctx, invoice.TeamID); err != nil {
		log.Error("Failed to end subscriptions after a refund", "team_id", invoice.TeamID, "error", err)
	}
	return invoice, nil
}

// runsOn returns the subscriptions whose current time was paid with an invoice:
// its own, unless that was charged again since, and later ones.
func (s *SubscriptionService) runsOn(db *gorm.DB, invoice *models.Invoice) ([]models.Subscription, error) {
	rows, err := withoutPayment(db, invoice.TeamID, invoice.ID)
	if err != nil {
		return nil, err
	}
	var newer int64
	if err := db.Model(&models.Invoice{}).Where("subscription_id = ? AND id > ? AND refunded_at IS NULL", invoice.SubscriptionID, invoice.ID).Count(&newer).Error; err != nil {
		return nil, err
	}
	if newer > 0 {
		return rows, nil
	}
	var own []models.Subscription
	if err := db.Where("id = ?", invoice.SubscriptionID).Find(&own).Error; err != nil {
		return nil, err
	}
	return append(own, rows...), nil
}

// withoutPayment returns the subscriptions that got time before their first
// charge from a payment that was refunded since. The invoice with the given id
// counts as refunded too.
func withoutPayment(db *gorm.DB, teamID, refundingID uint) ([]models.Subscription, error) {
	var invoices []models.Invoice
	if err := db.Where("team_id = ? AND period_end IS NOT NULL", teamID).Find(&invoices).Error; err != nil {
		return nil, err
	}
	isRefunded := func(invoice models.Invoice) bool { return invoice.RefundedAt != nil || invoice.ID == refundingID }
	if !slices.ContainsFunc(invoices, isRefunded) {
		return nil, nil
	}
	var rows []models.Subscription
	err := db.Where("team_id = ? AND starts_at IS NOT NULL AND (status NOT IN ? OR paid_until > ?)", teamID, finalStatuses, time.Now().UTC()).
		Where("NOT EXISTS (SELECT 1 FROM invoice WHERE invoice.subscription_id = subscription.id)").
		Order("id").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rows, func(row models.Subscription) bool {
		lost, kept := false, false
		for _, invoice := range invoices {
			if !invoice.PeriodEnd.After(row.CreatedAt) {
				continue
			}
			if isRefunded(invoice) {
				lost = lost || invoice.CreatedAt.Before(row.CreatedAt)
			} else if !invoice.PeriodEnd.Before(*row.StartsAt) {
				kept = true
			}
		}
		return !lost || kept
	}), nil
}

// endPaidTime ends a subscription's time now. One that is approved later gets
// no time before its first charge either.
func endPaidTime(db *gorm.DB, row *models.Subscription) error {
	now := time.Now().UTC()
	return db.Model(&models.Subscription{}).Where("id = ? AND (paid_until IS NULL OR paid_until > ?)", row.ID, now).Update("paid_until", now).Error
}
