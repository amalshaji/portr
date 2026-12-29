package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"github.com/amalshaji/portr/internal/server/usage"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
)

const day = 24 * time.Hour

// reminderDays is how late a payment is when the owner is emailed. The last
// email says that tunnels are paused.
var reminderDays = []time.Duration{0, 3 * day, 6 * day, teamrules.LateRenewal}

// PaymentReminderService emails owners whose payment failed. Razorpay itself
// announces every charge before it takes the money.
type PaymentReminderService struct {
	db     *gorm.DB
	mailer Mailer
	url    string
}

func NewPaymentReminderService(db *gorm.DB, cfg *serverConfig.AdminConfig) *PaymentReminderService {
	return &PaymentReminderService{db: db, mailer: NewMailer(cfg), url: cfg.DomainAddress()}
}

func (s *PaymentReminderService) Send(ctx context.Context) error {
	if s.mailer == nil {
		return nil
	}
	db, now := s.db.WithContext(ctx), time.Now().UTC()
	var teamIDs []uint
	// The extra days are for a server that was off when tunnels paused.
	err := db.Model(&models.Subscription{}).Where("paid_until <= ? AND paid_until > ? AND status NOT IN ?", now, now.Add(-teamrules.LateRenewal-3*day), finalStatuses).
		Distinct().Order("team_id").Pluck("team_id", &teamIDs).Error
	if err != nil {
		return err
	}
	rules, err := teamrules.Load(ctx, s.db, teamIDs)
	if err != nil {
		return err
	}
	var failed error
	for _, teamID := range teamIDs {
		team, ok := rules[teamID]
		hasOtherPlan := team.Plan != "" && (team.PlanUntil == nil || team.PlanUntil.After(now))
		if !ok || team.Suspended || hasOtherPlan {
			continue
		}
		if err := s.remind(ctx, teamID, now); err != nil {
			failed = errors.Join(failed, fmt.Errorf("team %d: %w", teamID, err))
		}
	}
	return failed
}

func (s *PaymentReminderService) remind(ctx context.Context, teamID uint, now time.Time) error {
	db := s.db.WithContext(ctx)
	subscription, err := currentSubscription(db, teamID)
	if err != nil || subscription == nil || !isLate(subscription, now) {
		return err
	}
	due := 0
	for _, after := range reminderDays {
		if now.Sub(*subscription.PaidUntil) >= after {
			due++
		}
	}
	// Claiming the email first means that it is never sent twice.
	claimed := db.Model(&models.Subscription{}).Where("id = ? AND reminders_sent < ?", subscription.ID, due).Update("reminders_sent", due)
	if claimed.Error != nil || claimed.RowsAffected == 0 {
		return claimed.Error
	}
	err = s.email(ctx, subscription, due == len(reminderDays))
	if err != nil {
		// Try again at the next run.
		if err := db.Model(&models.Subscription{}).Where("id = ?", subscription.ID).Update("reminders_sent", subscription.RemindersSent).Error; err != nil {
			log.Error("Failed to plan another payment reminder", "team_id", teamID, "error", err)
		}
	}
	return err
}

func (s *PaymentReminderService) email(ctx context.Context, subscription *models.Subscription, paused bool) error {
	db := s.db.WithContext(ctx)
	var owner models.TeamUser
	if err := db.Preload("User").Preload("Team").Where("team_id = ? AND role = ?", subscription.TeamID, models.RoleOwner).First(&owner).Error; err != nil {
		return err
	}
	var plan models.Plan
	if err := db.First(&plan, "id = ?", subscription.Plan).Error; err != nil {
		return err
	}
	name := strings.Join(strings.Fields(owner.Team.Name), " ")
	pausesAt := subscription.PaidUntil.Add(teamrules.LateRenewal).In(usage.Zone(true)).Format("2 January")
	subject := "Your Portr payment failed"
	body := fmt.Sprintf(`We could not take the payment for the %s plan of your team "%s".

Tunnels keep working until %s. After that they pause until you pay. Nothing is
deleted.
`, plan.Name, name, pausesAt)
	if paused {
		subject = "Your Portr team's tunnels are paused"
		body = fmt.Sprintf(`The payment for the %s plan of your team "%s" is still missing, so its tunnels
are paused. They work again as soon as you pay. Nothing was deleted.
`, plan.Name, name)
	}
	return s.mailer.Send(ctx, owner.User.Email, subject, body+"\nPay or cancel in the dashboard:\n\n"+s.url+"/"+owner.Team.Slug+"/billing\n")
}
