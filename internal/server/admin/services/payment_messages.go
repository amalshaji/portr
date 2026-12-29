package services

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrPaymentSignature = errors.New("payment message is not from Razorpay")

// statusOrder decides between messages made in the same second. A subscription
// never leaves the last three.
var statusOrder = []string{"created", "authenticated", "active", "pending", "halted", "paused", "completed", "expired", "cancelled"}

var finalStatuses = []string{"completed", "expired", "cancelled"}

// PaymentMessageService keeps subscriptions and invoices in step with the
// messages that Razorpay sends. A message may arrive twice, late or out of
// order, and handling it again changes nothing.
type PaymentMessageService struct {
	db     *gorm.DB
	secret string
}

func NewPaymentMessageService(db *gorm.DB, secret string) *PaymentMessageService {
	return &PaymentMessageService{db: db, secret: secret}
}

type paymentMessage struct {
	Event     string `json:"event"`
	CreatedAt int64  `json:"created_at"`
	Payload   struct {
		Subscription struct {
			Entity razorpaySubscription `json:"entity"`
		} `json:"subscription"`
		Payment struct {
			Entity razorpayPayment `json:"entity"`
		} `json:"payment"`
	} `json:"payload"`
}

type razorpaySubscription struct {
	ID           string          `json:"id"`
	Status       string          `json:"status"`
	CurrentStart int64           `json:"current_start"`
	CurrentEnd   int64           `json:"current_end"`
	Notes        json.RawMessage `json:"notes"`
}

type razorpayPayment struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
	Method    string `json:"method"`
	InvoiceID string `json:"invoice_id"`
	CreatedAt int64  `json:"created_at"`
}

// owner reads the team and plan that Portr put on the subscription. Other
// subscriptions on the same Razorpay account have none.
func (s *razorpaySubscription) owner() (teamID uint, plan string, ok bool) {
	// Razorpay sends an empty list when there are no notes.
	var notes map[string]any
	if json.Unmarshal(s.Notes, &notes) != nil {
		return 0, "", false
	}
	id, err := strconv.ParseUint(fmt.Sprint(notes["team_id"]), 10, 31)
	plan, _ = notes["plan"].(string)
	return uint(id), plan, err == nil && id > 0 && models.IsPlan(plan)
}

func (s *PaymentMessageService) isSigned(body []byte, signature string) bool {
	given, err := hex.DecodeString(signature)
	if err != nil || s.secret == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(s.secret))
	mac.Write(body)
	return hmac.Equal(given, mac.Sum(nil))
}

// Handle applies one message. An error other than ErrPaymentSignature means
// that Razorpay should send it again. Messages that can never be used are only
// logged, because Razorpay turns off an address that keeps refusing them.
func (s *PaymentMessageService) Handle(ctx context.Context, body []byte, signature string) error {
	if !s.isSigned(body, signature) {
		return ErrPaymentSignature
	}
	var message paymentMessage
	if err := json.Unmarshal(body, &message); err != nil {
		log.Error("Could not read a payment message", "error", err)
		return nil
	}
	if !strings.HasPrefix(message.Event, "subscription.") {
		return nil
	}
	entity := &message.Payload.Subscription.Entity
	teamID, plan, ok := entity.owner()
	if !ok || entity.ID == "" || message.CreatedAt <= 0 || !slices.Contains(statusOrder, entity.Status) {
		log.Warn("Ignored a payment message without a team, plan or known status", "event", message.Event, "subscription", entity.ID, "status", entity.Status)
		return nil
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return apply(tx, &message, teamID, plan)
	})
}

func apply(tx *gorm.DB, message *paymentMessage, teamID uint, plan string) error {
	// The lock waits for a deletion of the team that is under way, so that one of
	// the two sees the other.
	err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Select("id").First(&models.Team{}, teamID).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	teamGone := err != nil

	entity, sentAt := &message.Payload.Subscription.Entity, time.Unix(message.CreatedAt, 0).UTC()
	created := models.Subscription{TeamID: teamID, RazorpayID: entity.ID, Plan: plan, Status: entity.Status, StatusAt: sentAt}
	if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "razorpay_id"}}, DoNothing: true}).Create(&created).Error; err != nil {
		return err
	}
	// The lock makes messages for one subscription wait for each other.
	var subscription models.Subscription
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("razorpay_id = ?", entity.ID).First(&subscription).Error; err != nil {
		return err
	}
	if subscription.TeamID != teamID {
		log.Error("Ignored a payment message that moves a subscription to another team", "subscription", entity.ID, "team_id", subscription.TeamID)
		return nil
	}

	if isNewer(&subscription, entity.Status, sentAt) {
		subscription.Status, subscription.StatusAt, subscription.Plan = entity.Status, sentAt, plan
	}
	if teamGone && canCharge(&subscription) {
		log.Error("A deleted team has a subscription that can still charge, cancel it in Razorpay", "subscription", entity.ID, "team_id", teamID)
	}
	// An authorized payment has not been taken yet.
	payment := &message.Payload.Payment.Entity
	if message.Event == "subscription.charged" && payment.ID != "" && payment.Status == "captured" && payment.Amount > 0 {
		periodEnd := unixTime(entity.CurrentEnd)
		invoice := models.Invoice{
			TeamID:            teamID,
			SubscriptionID:    subscription.ID,
			RazorpayPaymentID: payment.ID,
			RazorpayInvoiceID: payment.InvoiceID,
			Plan:              plan,
			Amount:            payment.Amount,
			Currency:          payment.Currency,
			Method:            payment.Method,
			PeriodStart:       unixTime(entity.CurrentStart),
			PeriodEnd:         periodEnd,
			PaidAt:            sentAt,
		}
		if at := unixTime(payment.CreatedAt); at != nil {
			invoice.PaidAt = *at
		}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "razorpay_payment_id"}}, DoNothing: true}).Create(&invoice).Error; err != nil {
			return err
		}
		if periodEnd != nil && (subscription.PaidUntil == nil || periodEnd.After(*subscription.PaidUntil)) {
			subscription.PaidUntil = periodEnd
		}
	} else if message.Event == "subscription.charged" {
		log.Error("Ignored a charge without a payment that was taken", "subscription", entity.ID, "payment", payment.ID, "status", payment.Status)
	}
	return tx.Save(&subscription).Error
}

func isNewer(subscription *models.Subscription, status string, sentAt time.Time) bool {
	switch {
	case slices.Contains(finalStatuses, subscription.Status):
		return false
	case slices.Contains(finalStatuses, status):
		return true
	case sentAt.Equal(subscription.StatusAt):
		return slices.Index(statusOrder, status) > slices.Index(statusOrder, subscription.Status)
	default:
		return sentAt.After(subscription.StatusAt)
	}
}

// canCharge reports whether Razorpay may still take money for a subscription.
func canCharge(subscription *models.Subscription) bool {
	return !slices.Contains(finalStatuses, subscription.Status)
}

func unixTime(seconds int64) *time.Time {
	if seconds <= 0 {
		return nil
	}
	at := time.Unix(seconds, 0).UTC()
	return &at
}

// PaidSubscription returns the subscription that a team has paid for at a
// moment, or nil. While someone changes plans, the bigger one counts.
func PaidSubscription(db *gorm.DB, teamID uint, at time.Time) (*models.Subscription, error) {
	var subscriptions []models.Subscription
	if err := db.Where("team_id = ? AND paid_until > ?", teamID, at.UTC()).Order("paid_until DESC").Find(&subscriptions).Error; err != nil {
		return nil, err
	}
	if len(subscriptions) == 0 {
		return nil, nil
	}
	for i := range subscriptions {
		if subscriptions[i].Plan == models.PlanTeam {
			return &subscriptions[i], nil
		}
	}
	return &subscriptions[0], nil
}
