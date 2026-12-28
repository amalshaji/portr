package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
)

// fullTeamNotice tells a team's owner that someone could not join, because only
// the owner can choose a bigger plan. One email a day is enough.
type fullTeamNotice struct {
	db     *gorm.DB
	mailer Mailer
	sent   *ratelimit.Limiter
}

func newFullTeamNotice(db *gorm.DB, mailer Mailer) *fullTeamNotice {
	return &fullTeamNotice{db: db, mailer: mailer, sent: ratelimit.New(ratelimit.Rule{Burst: 1, Every: 24 * time.Hour})}
}

// send emails the owner if joining failed because the team is full.
func (n *fullTeamNotice) send(ctx context.Context, teamID uint, user *models.User, joinErr error) {
	var refusal *teamrules.Refusal
	if n.mailer == nil || !errors.As(joinErr, &refusal) || refusal.Code != teamrules.CodePeopleLimit {
		return
	}
	if _, ok := n.sent.Take(fmt.Sprint(teamID)); !ok {
		return
	}
	var owner models.TeamUser
	if err := n.db.WithContext(ctx).Preload("User").Preload("Team").
		Where("team_id = ? AND role = ?", teamID, models.RoleOwner).First(&owner).Error; err != nil {
		log.Error("Failed to find the owner of a full team", "team_id", teamID, "error", err)
		return
	}
	body := fmt.Sprintf(`%s tried to join your team "%s" on Portr, but the team is full.

%s.

They can try again once there is room.
`, user.Email, strings.Join(strings.Fields(owner.Team.Name), " "), refusal.Message)
	if err := n.mailer.Send(ctx, owner.User.Email, "Someone could not join your team on Portr", body); err != nil {
		log.Error("Failed to tell an owner that their team is full", "team_id", teamID, "error", err)
	}
}
