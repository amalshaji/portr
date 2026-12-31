package services

import (
	"context"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"gorm.io/gorm"
)

// SubscriptionState is what the owner sees about the team's payments.
type SubscriptionState struct {
	// Plan is what the team has paid for, also in the days after a failed
	// payment. It is empty when tunnels are paused.
	Plan string `json:"plan"`
	// PaidUntil is the end of the paid time. It can be in the past.
	PaidUntil *time.Time `json:"paid_until"`
	// NextPlan is what the next payment is for. It is empty once the owner has
	// cancelled, and differs from Plan before a move to Solo.
	NextPlan string `json:"next_plan"`
	// Overdue is true when a payment failed. Tunnels pause at PausesAt.
	Overdue  bool       `json:"overdue"`
	PausesAt *time.Time `json:"pauses_at"`
}

func (s *SubscriptionService) State(ctx context.Context, teamID uint) (*SubscriptionState, error) {
	return LoadSubscriptionState(ctx, s.db, teamID)
}

// LoadSubscriptionState works without Razorpay, from what it told us before.
func LoadSubscriptionState(ctx context.Context, db *gorm.DB, teamID uint) (*SubscriptionState, error) {
	db, now := db.WithContext(ctx), time.Now()
	var state SubscriptionState
	paid, err := PaidSubscription(db, teamID, now)
	if err != nil {
		return nil, err
	}
	if paid != nil {
		state.Plan, state.PaidUntil = paid.Plan, paid.PaidUntil
	}
	next, err := currentSubscription(db, teamID)
	if err != nil || next == nil {
		return &state, err
	}
	state.NextPlan = next.Plan
	if state.Plan == "" {
		pausesAt := next.PaidUntil.Add(teamrules.LateRenewal)
		state.PaidUntil = next.PaidUntil
		state.Overdue, state.PausesAt = isLate(next, now), &pausesAt
		if pausesAt.After(now) {
			state.Plan = next.Plan
		}
	}
	return &state, nil
}

// currentSubscription returns the subscription that takes the next payment, or
// nil. One that was approved a moment ago and not yet paid does not count.
func currentSubscription(db *gorm.DB, teamID uint) (*models.Subscription, error) {
	var rows []models.Subscription
	err := db.Where("team_id = ? AND paid_until IS NOT NULL AND status <> ? AND status NOT IN ?", teamID, "created", finalStatuses).
		Order("id DESC").Limit(1).Find(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

// renewalTime is how long a normal renewal can take. A UPI payment often arrives
// 24 to 36 hours after Razorpay asks for it.
const renewalTime = 48 * time.Hour

// isLate reports whether the next payment failed. Razorpay's message about that
// can be lost, so a renewal that takes too long counts too.
func isLate(subscription *models.Subscription, now time.Time) bool {
	late := now.Sub(*subscription.PaidUntil)
	return late >= 0 && (subscription.Status == "pending" || subscription.Status == "halted") || late >= renewalTime
}
