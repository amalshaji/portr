package services

import (
	"context"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

// Errors about payments that staff have to act on are logged with alert=payments
// right after the text. The hosted server's monitoring looks for that, see
// deploy/hosted/monitor.sh.

// slowestRenewal is how long after the due date a normal renewal can still be on
// its way. Razorpay says that a UPI payment typically arrives 24 to 36 hours
// after it is started.
const slowestRenewal = 48 * time.Hour

// MissingPaymentMessages counts the subscriptions that Razorpay should have
// charged by now without a word about it. A failed charge would have made them
// pending or halted.
func MissingPaymentMessages(ctx context.Context, db *gorm.DB) (int64, error) {
	var count int64
	err := db.WithContext(ctx).Model(&models.Subscription{}).
		Where("status IN ? AND paid_until < ?", []string{"authenticated", "active"}, time.Now().UTC().Add(-slowestRenewal)).
		Count(&count).Error
	return count, err
}
