package services

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
)

const suspensionReasonLimit = 500

var (
	ErrSuspensionReason  = errors.New("suspension reason is missing or too long")
	ErrOwnsSuspendedTeam = errors.New("user owns a suspended team")
)

// Suspend stops a team's tunnels. The tunnel server closes the open ones at its
// next check. Its payments end too, and the time it has paid for stays. Suspending a team again only changes the reason.
func (s *TeamService) Suspend(ctx context.Context, slug, reason string) (*models.Team, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > suspensionReasonLimit {
		return nil, ErrSuspensionReason
	}
	team, err := s.setSuspension(ctx, slug, map[string]any{
		"suspended_at":     gorm.Expr("COALESCE(suspended_at, ?)", time.Now().UTC()),
		"suspended_reason": reason,
	})
	if err != nil || s.billing == nil {
		return team, err
	}
	// Nobody pays for tunnels that they cannot open. The suspension holds even if
	// Razorpay is down, and an hourly job tries again.
	if err := s.billing.Settle(ctx, team.ID); err != nil {
		log.Error("Failed to end the payments of a suspended team", "team_id", team.ID, "error", err)
	}
	return team, nil
}

func (s *TeamService) Unsuspend(ctx context.Context, slug string) (*models.Team, error) {
	return s.setSuspension(ctx, slug, map[string]any{"suspended_at": nil, "suspended_reason": ""})
}

func (s *TeamService) setSuspension(ctx context.Context, slug string, values map[string]any) (*models.Team, error) {
	db := s.db.WithContext(ctx)
	if err := db.Model(&models.Team{}).Where("slug = ?", slug).Updates(values).Error; err != nil {
		return nil, err
	}
	var team models.Team
	err := db.Where("slug = ?", slug).First(&team).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrTeamNotFound
	}
	return &team, err
}

// ownsSuspendedTeam also counts a suspended team that its owner has deleted, for
// as long as it is kept.
func (s *TeamService) ownsSuspendedTeam(ctx context.Context, userID uint) (bool, error) {
	db := s.db.WithContext(ctx)
	owned := db.Model(&models.TeamUser{}).Select("team_id").Where("user_id = ? AND role = ?", userID, models.RoleOwner)
	deleted := db.Model(&models.DeletedTeamMember{}).Select("team_id").Where("user_id = ? AND role = ?", userID, models.RoleOwner)
	var count int64
	err := db.Unscoped().Model(&models.Team{}).
		Where("suspended_at IS NOT NULL AND (id IN (?) OR id IN (?))", owned, deleted).Count(&count).Error
	return count > 0, err
}
