package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
)

var ErrAlreadySubscribed = errors.New("the team already has a subscription")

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

// SubscriptionService starts subscriptions. Only Razorpay's messages say that
// one was paid, see PaymentMessageService.
type SubscriptionService struct {
	db       *gorm.DB
	razorpay *RazorpayService
	// starting holds one lock per team. A database lock would stay open while
	// waiting for Razorpay. Hosted Portr runs one dashboard server.
	starting sync.Map
}

func NewSubscriptionService(db *gorm.DB, razorpay *RazorpayService) *SubscriptionService {
	return &SubscriptionService{db: db, razorpay: razorpay}
}

// Start returns the id of a subscription that the team can pay for. Opening the
// payment window again, or in a second tab, returns the same one, so a team
// cannot pay twice.
func (s *SubscriptionService) Start(ctx context.Context, teamID uint, plan PlanPrice) (string, error) {
	lock, _ := s.starting.LoadOrStore(teamID, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()
	db := s.db.WithContext(ctx)

	paid, err := PaidSubscription(db, teamID, time.Now())
	if err != nil {
		return "", err
	}
	if paid != nil {
		return "", ErrAlreadySubscribed
	}
	if plan.ID == models.PlanSolo {
		if err := checkSoloFits(db, teamID); err != nil {
			return "", err
		}
	}
	planID, err := s.razorpay.MonthlyPlan(ctx, plan.ID, "Portr "+plan.Name, plan.Amount, plan.Currency)
	if err != nil {
		return "", err
	}

	reusable, err := s.settleEarlier(ctx, teamID, planID)
	if err != nil || reusable != "" {
		return reusable, err
	}

	created, err := s.razorpay.CreateSubscription(ctx, RazorpaySubscriptionInput{
		PlanID:     planID,
		TotalCount: subscriptionMonths,
		ExpireBy:   time.Now().Add(unpaidSubscriptionLife).Unix(),
		Notes:      map[string]string{"team_id": strconv.FormatUint(uint64(teamID), 10), "plan": plan.ID},
	})
	if err != nil {
		return "", err
	}
	row := models.Subscription{TeamID: teamID, RazorpayID: created.ID, Plan: plan.ID, Status: created.Status, StatusAt: time.Unix(created.CreatedAt, 0).UTC()}
	if err := db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "razorpay_id"}}, DoNothing: true}).Create(&row).Error; err != nil {
		return "", err
	}
	return created.ID, nil
}

// settleEarlier asks Razorpay about the team's earlier subscriptions, because
// its messages can be late. It returns an unpaid one for the same plan, cancels
// unpaid ones for other plans and ones whose renewal failed for good, and fails
// when one is in use.
func (s *SubscriptionService) settleEarlier(ctx context.Context, teamID uint, planID string) (string, error) {
	var earlier []models.Subscription
	if err := s.db.WithContext(ctx).Where("team_id = ? AND status NOT IN ?", teamID, finalStatuses).Order("id").Find(&earlier).Error; err != nil {
		return "", err
	}
	reusable := ""
	for _, row := range earlier {
		current, err := s.razorpay.GetSubscription(ctx, row.RazorpayID)
		if errors.Is(err, ErrRazorpayNotFound) {
			// Made with other API keys, such as test keys.
			log.Warn("Razorpay does not know a subscription", "team_id", teamID, "subscription", row.RazorpayID)
			continue
		}
		if err != nil {
			return "", err
		}
		if current.Status == "created" && current.PlanID == planID && reusable == "" {
			reusable = current.ID
			continue
		}
		// Razorpay has given up on a halted one and never charges it again, so
		// the owner has to approve a new payment.
		if current.Status == "created" || current.Status == "halted" {
			if current, err = s.razorpay.CancelSubscription(ctx, row.RazorpayID); err != nil {
				return "", err
			}
		}
		if !slices.Contains(finalStatuses, current.Status) {
			return "", ErrAlreadySubscribed
		}
		if err := s.db.WithContext(ctx).Model(&models.Subscription{}).Where("id = ?", row.ID).
			Updates(map[string]any{"status": current.Status, "status_at": time.Now().UTC()}).Error; err != nil {
			return "", err
		}
	}
	return reusable, nil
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
