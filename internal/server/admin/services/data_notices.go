package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/support"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"github.com/amalshaji/portr/internal/server/usage"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
)

// DataNoticeService emails owners once per period when 80% of their plan's data
// is used, and once when all of it is.
type DataNoticeService struct {
	db     *gorm.DB
	mailer Mailer
	url    string
}

func NewDataNoticeService(db *gorm.DB, cfg *serverConfig.AdminConfig) *DataNoticeService {
	return &DataNoticeService{db: db, mailer: NewMailer(cfg), url: cfg.DomainAddress()}
}

// Send looks at the teams that had traffic today or yesterday.
func (s *DataNoticeService) Send(ctx context.Context) error {
	if s.mailer == nil {
		return nil
	}
	db := s.db.WithContext(ctx)
	yesterday := time.Now().In(usage.Zone(true)).AddDate(0, 0, -1).Format(time.DateOnly)
	var teamIDs []uint
	if err := db.Model(&models.UsageTeamDaily{}).Where("day >= ?", yesterday).Distinct().Order("team_id").Pluck("team_id", &teamIDs).Error; err != nil {
		return err
	}
	rules, err := teamrules.Load(ctx, s.db, teamIDs)
	if err != nil {
		return err
	}
	var failed error
	for _, teamID := range teamIDs {
		team, ok := rules[teamID]
		if !ok || team.Suspended || team.Data == nil || team.Data.Used < team.Data.Limit/5*4 {
			continue
		}
		if err := s.notify(ctx, teamID, team); err != nil {
			failed = errors.Join(failed, fmt.Errorf("team %d: %w", teamID, err))
		}
	}
	return failed
}

func (s *DataNoticeService) notify(ctx context.Context, teamID uint, team teamrules.Rules) error {
	column := "data_warned_for"
	if team.Data.Used >= team.Data.Limit {
		column = "data_paused_for"
	}
	// A team that changes to another plan is told again.
	about := team.Data.StartDay() + " " + team.Plan
	db := s.db.WithContext(ctx)
	// Claiming the email first means that it is never sent twice.
	claimed := db.Model(&models.Team{}).Where("id = ? AND "+column+" <> ?", teamID, about).Update(column, about)
	if claimed.Error != nil || claimed.RowsAffected == 0 {
		return claimed.Error
	}
	err := s.email(ctx, teamID, team)
	if err != nil {
		// Try again at the next run.
		if err := db.Model(&models.Team{}).Where("id = ?", teamID).Update(column, "").Error; err != nil {
			log.Error("Failed to plan another data limit email", "team_id", teamID, "error", err)
		}
	}
	return err
}

func (s *DataNoticeService) email(ctx context.Context, teamID uint, team teamrules.Rules) error {
	var owner models.TeamUser
	if err := s.db.WithContext(ctx).Preload("User").Preload("Team").
		Where("team_id = ? AND role = ?", teamID, models.RoleOwner).First(&owner).Error; err != nil {
		return err
	}
	name := strings.Join(strings.Fields(owner.Team.Name), " ")
	next := team.Data.End.Format("2 January")
	subject := "Your Portr team has used 80% of its data"
	body := fmt.Sprintf(`Your team "%s" has used %d%% of the %d GB of data in its %s plan.

When all of it is used, the team's tunnels pause until %s, when the next period
starts.
`, name, team.Data.Used*100/team.Data.Limit, team.Limits.MaxDataGB, team.Limits.Name, next)
	if team.Data.Used >= team.Data.Limit {
		subject = "Your Portr team's tunnels are paused"
		body = fmt.Sprintf(`Your team "%s" has used the %d GB of data in its %s plan, so its tunnels are
paused. The next period starts on %s. Tunnels that are still running on your
team's computers come back by themselves then.
`, name, team.Limits.MaxDataGB, team.Limits.Name, next)
	}
	if team.Plan == models.PlanSolo {
		body += "\nThe Team plan has more data. You can change plans in the dashboard:\n\n"
	} else {
		body += "\n" + support.Contact() + " if your team needs more. Your traffic is in the dashboard:\n\n"
	}
	return s.mailer.Send(ctx, owner.User.Email, subject, body+s.url+"/"+owner.Team.Slug+"/overview\n")
}
