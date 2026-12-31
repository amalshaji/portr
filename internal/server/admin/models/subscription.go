package models

import "time"

const (
	PlanSolo = "solo"
	PlanTeam = "team"
)

func IsPlan(name string) bool {
	return name == PlanSolo || name == PlanTeam
}

// Subscription is what Razorpay last said about a team's subscription.
type Subscription struct {
	Model
	Timestamps
	TeamID     uint   `gorm:"not null;index"`
	RazorpayID string `gorm:"uniqueIndex;not null"`
	Plan       string `gorm:"not null"`
	// Status is one of Razorpay's own: created, authenticated, active, pending,
	// halted, paused, cancelled, completed or expired.
	Status string `gorm:"not null"`
	// StatusAt is when the message with this status was made. Messages can
	// arrive out of order.
	StatusAt time.Time `gorm:"not null"`
	// PaidUntil is the end of the last period that was paid for. Only a payment
	// moves it, or approving a subscription that starts later.
	PaidUntil *time.Time
	// StartsAt is when the first payment is taken, if that is not at once. Until
	// then the team uses what it paid for its earlier plan.
	StartsAt *time.Time
	// RemindersSent counts the emails about the payment that is late now.
	RemindersSent int `gorm:"not null;default:0"`
	// NewOwnerID is the member who becomes the team's owner when this
	// subscription is paid. It is empty again after that.
	NewOwnerID *uint
}

func (Subscription) TableName() string {
	return "subscription"
}

// Invoice is a payment that Razorpay took for one period.
type Invoice struct {
	Model
	Timestamps
	TeamID            uint   `gorm:"not null;index"`
	SubscriptionID    uint   `gorm:"not null"`
	RazorpayPaymentID string `gorm:"uniqueIndex;not null"`
	RazorpayInvoiceID string `gorm:"not null;default:''"`
	Plan              string `gorm:"not null"`
	// Amount is in paise when Currency is INR.
	Amount      int64  `gorm:"not null"`
	Currency    string `gorm:"not null"`
	Method      string `gorm:"not null;default:''"`
	PeriodStart *time.Time
	PeriodEnd   *time.Time
	PaidAt      time.Time `gorm:"not null"`
	// RefundedAt is set when staff gave the whole payment back.
	RefundedAt       *time.Time
	RazorpayRefundID string `gorm:"not null;default:''"`
}

func (Invoice) TableName() string {
	return "invoice"
}
