package services

import (
	"context"
	"errors"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

var (
	ErrUnknownPlan = errors.New("there is no such plan")
	ErrPlanEnded   = errors.New("the end date must be in the future")
)

// GivePlan sets the plan that staff give a team, or takes it back if plan is
// empty. A plan that the team pays for is not touched, and the bigger of the
// two counts.
func GivePlan(ctx context.Context, db *gorm.DB, teamID uint, plan string, until *time.Time) error {
	if plan == "" {
		until = nil
	} else if !models.IsPlan(plan) {
		return ErrUnknownPlan
	}
	if until != nil {
		if !until.After(time.Now()) {
			return ErrPlanEnded
		}
		utc := until.UTC()
		until = &utc
	}
	result := db.WithContext(ctx).Model(&models.Team{}).Where("id = ?", teamID).
		Updates(map[string]any{"given_plan": plan, "given_plan_until": until})
	if result.Error == nil && result.RowsAffected == 0 {
		return ErrTeamNotFound
	}
	return result.Error
}
