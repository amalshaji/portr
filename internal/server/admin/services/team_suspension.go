package services

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

const suspensionReasonLimit = 500

var ErrSuspensionReason = errors.New("suspension reason is missing or too long")

// Suspend stops a team's tunnels. The tunnel server closes the open ones at its
// next check. Suspending a team again only changes the reason.
func (s *TeamService) Suspend(ctx context.Context, slug, reason string) (*models.Team, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > suspensionReasonLimit {
		return nil, ErrSuspensionReason
	}
	return s.setSuspension(ctx, slug, map[string]any{
		"suspended_at":     gorm.Expr("COALESCE(suspended_at, ?)", time.Now().UTC()),
		"suspended_reason": reason,
	})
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
