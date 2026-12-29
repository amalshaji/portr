package services

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// Ten years of months. The owner can subscribe again after that.
	subscriptionMonths = 120
	// How long an opened but unpaid payment window can still be used.
	unpaidSubscriptionLife = 24 * time.Hour
	// A first payment that is due sooner than this is taken at once.
	shortestDelay = time.Hour
)

var (
	ErrAlreadySubscribed = errors.New("the team already has a subscription")
	ErrRenewingNow       = errors.New("the team's subscription is about to renew")
	ErrNoSubscription    = errors.New("the team has no subscription to cancel")
	ErrPaymentNotFound   = errors.New("no such payment")
)

// SoloTooManyPeopleError says how many people and invites have to go first.
type SoloTooManyPeopleError struct{ Extra int64 }

func (e SoloTooManyPeopleError) Error() string {
	return fmt.Sprintf("the team has %d people or invites too many for Solo", e.Extra)
}

// PlanPrice is a plan as the server sells it.
type PlanPrice struct {
	ID       string
	Name     string
	Amount   int
	Currency string
}

// SubscriptionService starts, changes and ends subscriptions. Only Razorpay's
// messages say that one was paid, see PaymentMessageService.
//
// A subscription is never changed, because Razorpay cannot do that for UPI. The
// owner approves a new one instead. It is first charged when the money for the
// earlier one is used up, and the earlier one is cancelled at once. Paid time
// stays in PaidUntil, so cancelling at Razorpay takes nothing from the team.
type SubscriptionService struct {
	db       *gorm.DB
	razorpay *RazorpayService
	// teams holds one lock per team. A database lock would stay open while
	// waiting for Razorpay. Hosted Portr runs one dashboard server.
	teams sync.Map
}

func NewSubscriptionService(db *gorm.DB, razorpay *RazorpayService) *SubscriptionService {
	return &SubscriptionService{db: db, razorpay: razorpay}
}

// lock waits for other changes to the team's subscriptions. Call the result to
// unlock.
func (s *SubscriptionService) lock(teamID uint) func() {
	lock, _ := s.teams.LoadOrStore(teamID, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	return lock.(*sync.Mutex).Unlock
}

// StartedSubscription is ready for the payment window.
type StartedSubscription struct {
	ID string
	// StartsAt is when the first payment is taken. Nil means at once.
	StartsAt *time.Time
}

// Start prepares a subscription that the team can pay for, also when it already
// has another plan. Opening the payment window again, or in a second tab,
// returns the same one, so a team cannot pay twice.
func (s *SubscriptionService) Start(ctx context.Context, teamID uint, plan PlanPrice) (*StartedSubscription, error) {
	defer s.lock(teamID)()
	return s.start(ctx, teamID, plan, nil)
}

// start needs the team's lock. With a new owner, who is a member of the team,
// the subscription replaces the one of the current owner.
func (s *SubscriptionService) start(ctx context.Context, teamID uint, plan PlanPrice, newOwnerID *uint) (*StartedSubscription, error) {
	db := s.db.WithContext(ctx)
	if err := checkNotSuspended(db, teamID); err != nil {
		return nil, err
	}
	if plan.ID == models.PlanSolo {
		if err := checkSoloFits(db, teamID); err != nil {
			return nil, err
		}
	}
	if err := s.settle(ctx, teamID); err != nil {
		return nil, err
	}
	unpaid, err := s.checkCurrent(ctx, teamID, plan.ID, newOwnerID != nil)
	if err != nil {
		return nil, err
	}
	startsAt, err := firstPayment(db, teamID, plan)
	if err != nil {
		return nil, err
	}
	planID, err := s.razorpay.MonthlyPlan(ctx, plan.ID, "Portr "+plan.Name, plan.Amount, plan.Currency)
	if err != nil {
		return nil, err
	}
	var reusable *StartedSubscription
	for i := range unpaid {
		row := &unpaid[i]
		if reusable == nil && row.remotePlanID == planID && sameStart(row.StartsAt, startsAt) && sameMember(row.NewOwnerID, newOwnerID) {
			reusable = &StartedSubscription{ID: row.RazorpayID, StartsAt: row.StartsAt}
			continue
		}
		if err := s.cancel(ctx, &row.Subscription); err != nil {
			return nil, err
		}
	}
	if reusable != nil {
		return reusable, nil
	}

	input := RazorpaySubscriptionInput{
		PlanID:     planID,
		TotalCount: subscriptionMonths,
		ExpireBy:   time.Now().Add(unpaidSubscriptionLife).Unix(),
		Notes:      map[string]string{"team_id": strconv.FormatUint(uint64(teamID), 10), "plan": plan.ID},
	}
	if startsAt != nil {
		input.StartAt = startsAt.Unix()
		input.ExpireBy = min(input.ExpireBy, input.StartAt)
	}
	created, err := s.razorpay.CreateSubscription(ctx, input)
	if err != nil {
		return nil, err
	}
	row := models.Subscription{TeamID: teamID, RazorpayID: created.ID, Plan: plan.ID, Status: created.Status, StatusAt: time.Unix(created.CreatedAt, 0).UTC(), StartsAt: startsAt, NewOwnerID: newOwnerID}
	if err := db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "razorpay_id"}}, DoNothing: true}).Create(&row).Error; err != nil {
		return nil, err
	}
	return &StartedSubscription{ID: created.ID, StartsAt: startsAt}, nil
}

type unpaidSubscription struct {
	models.Subscription
	remotePlanID string
}

// checkCurrent asks Razorpay about the team's subscriptions, because its
// messages can be late. It returns the unpaid ones, and fails when the team
// already pays for this plan or a payment is on its way. A new owner replaces
// the payments for the same plan too.
func (s *SubscriptionService) checkCurrent(ctx context.Context, teamID uint, plan string, newOwner bool) ([]unpaidSubscription, error) {
	rows, err := s.open(ctx, teamID)
	if err != nil {
		return nil, err
	}
	var unpaid []unpaidSubscription
	for _, row := range rows {
		current, err := s.razorpay.GetSubscription(ctx, row.RazorpayID)
		if errors.Is(err, ErrRazorpayNotFound) {
			// Made with other API keys, such as test keys.
			log.Warn("Razorpay does not know a subscription", "team_id", teamID, "subscription", row.RazorpayID)
			continue
		}
		if err != nil {
			return nil, err
		}
		switch current.Status {
		case "created":
			unpaid = append(unpaid, unpaidSubscription{Subscription: row, remotePlanID: current.PlanID})
		case "completed", "expired", "cancelled":
			if err := s.saveStatus(ctx, &row, current.Status); err != nil {
				return nil, err
			}
		case "authenticated", "active":
			if row.Plan == plan && !newOwner || row.PaidUntil == nil || !row.PaidUntil.After(time.Now()) {
				return nil, ErrAlreadySubscribed
			}
			if time.Until(*row.PaidUntil) < shortestDelay {
				return nil, ErrRenewingNow
			}
		}
		// The rest have a payment that failed. The team can pay with a new one.
	}
	return unpaid, nil
}

// open returns the subscriptions that Razorpay may still charge, or that can
// still be paid.
func (s *SubscriptionService) open(ctx context.Context, teamID uint) ([]models.Subscription, error) {
	var rows []models.Subscription
	err := s.db.WithContext(ctx).Where("team_id = ? AND status NOT IN ?", teamID, finalStatuses).Order("id").Find(&rows).Error
	return rows, err
}

// firstPayment returns when a new subscription has to be charged first, so that
// nobody pays twice for the same days. Nil means at once.
func firstPayment(db *gorm.DB, teamID uint, plan PlanPrice) (*time.Time, error) {
	now := time.Now().UTC()
	var paid []models.Subscription
	if err := db.Where("team_id = ? AND paid_until > ?", teamID, now).Find(&paid).Error; err != nil {
		return nil, err
	}
	start := now
	var smaller []uint
	for _, row := range paid {
		// Paid time on the same plan or a bigger one runs to its end.
		if row.Plan == plan.ID || row.Plan == models.PlanTeam {
			start = later(start, *row.PaidUntil)
		} else {
			smaller = append(smaller, row.ID)
		}
	}
	if start.Equal(now) && len(smaller) > 0 && plan.Amount > 0 {
		var invoices []models.Invoice
		if err := db.Where("subscription_id IN ? AND period_start IS NOT NULL AND period_end > ? AND refunded_at IS NULL", smaller, now).Find(&invoices).Error; err != nil {
			return nil, err
		}
		unused := 0.0
		for _, invoice := range invoices {
			if period := invoice.PeriodEnd.Sub(*invoice.PeriodStart); period > 0 {
				left := min(invoice.PeriodEnd.Sub(now), period)
				unused += float64(invoice.Amount) * float64(left) / float64(period)
			}
		}
		start = now.Add(time.Duration(unused / float64(plan.Amount) * float64(30*24*time.Hour)))
	}
	if start.Sub(now) < shortestDelay {
		return nil, nil
	}
	start = start.Truncate(time.Second)
	return &start, nil
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func sameStart(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Sub(*b).Abs() < shortestDelay
}

func sameMember(a, b *uint) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func checkSoloFits(db *gorm.DB, teamID uint) error {
	var people, invites int64
	if err := db.Model(&models.TeamUser{}).Where("team_id = ?", teamID).Count(&people).Error; err != nil {
		return err
	}
	if err := db.Model(&models.TeamInvite{}).Where("team_id = ? AND expires_at > ?", teamID, time.Now().UTC()).Count(&invites).Error; err != nil {
		return err
	}
	if extra := people + invites - 1; extra > 0 {
		return SoloTooManyPeopleError{Extra: extra}
	}
	return nil
}

// VerifyPayment reports whether Razorpay signed this payment for a subscription
// of this team. It does not turn the plan on.
func (s *SubscriptionService) VerifyPayment(ctx context.Context, teamID uint, subscriptionID, paymentID, signature string) (bool, error) {
	var owned int64
	err := s.db.WithContext(ctx).Model(&models.Subscription{}).Where("team_id = ? AND razorpay_id = ?", teamID, subscriptionID).Count(&owned).Error
	return owned > 0 && s.razorpay.VerifyPayment(subscriptionID, paymentID, signature), err
}

// Paid returns what the team has paid for, or nil.
func (s *SubscriptionService) Paid(ctx context.Context, teamID uint) (*models.Subscription, error) {
	return PaidSubscription(s.db.WithContext(ctx), teamID, time.Now())
}
