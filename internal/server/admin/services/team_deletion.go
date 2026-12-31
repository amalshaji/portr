package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// deletedTeamRetention is how long a deleted team can be restored, and how long
// nobody else gets its addresses. The privacy page promises this time.
const deletedTeamRetention = 30 * 24 * time.Hour

// unpaidSubscriptionLifetime is a little longer than the 24 hours in which a new
// subscription can be paid. After that nobody can pay it any more.
const unpaidSubscriptionLifetime = 25 * time.Hour

var (
	ErrOwnerRequired      = errors.New("only the owner can do this")
	ErrTeamNameMismatch   = errors.New("typed name is not the team's name")
	ErrSubscriptionActive = errors.New("team has a subscription that can still charge")
	ErrBillingNotStopped  = errors.New("team's payments could not be stopped")
)

// Delete takes a team away from its members. Without a membership no key works,
// open tunnels close within seconds and nobody can open the team. The row and
// what belongs to it stay until RemoveDeleted.
func (s *TeamService) Delete(ctx context.Context, owner *models.TeamUser, typedName string) error {
	if s.billing == nil {
		return s.delete(ctx, owner, typedName)
	}
	// Razorpay is asked before the transaction, so first find out whether the
	// deletion is allowed at all.
	var team models.Team
	if err := s.db.WithContext(ctx).First(&team, owner.TeamID).Error; err != nil {
		return err
	}
	if !owner.IsOwner() {
		return ErrOwnerRequired
	}
	if !isTeamName(&team, typedName) {
		return ErrTeamNameMismatch
	}
	// Nobody can start a subscription until the team is gone.
	defer s.billing.lock(team.ID)()
	rows, err := s.billing.open(ctx, team.ID)
	if err != nil {
		return err
	}
	if err := s.billing.cancelEach(ctx, rows); err != nil {
		return errors.Join(ErrBillingNotStopped, err)
	}
	return s.delete(ctx, owner, typedName)
}

func isTeamName(team *models.Team, typed string) bool {
	return strings.TrimSpace(typed) == strings.TrimSpace(team.Name)
}

func (s *TeamService) delete(ctx context.Context, owner *models.TeamUser, typedName string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		lock := clause.Locking{Strength: "UPDATE"}
		// Joining and inviting take this lock first too. It lets others add rows that refer to the team. They may hold a
		// member that is locked below.
		var team models.Team
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&team, owner.TeamID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrOwnerRequired
			}
			return err
		}
		var members []models.TeamUser
		if err := tx.Clauses(lock).Where("team_id = ?", team.ID).Order("id").Find(&members).Error; err != nil {
			return err
		}
		isOwner := false
		memberIDs := make([]uint, 0, len(members))
		former := make([]models.DeletedTeamMember, 0, len(members))
		for _, member := range members {
			isOwner = isOwner || member.ID == owner.ID && member.IsOwner()
			memberIDs = append(memberIDs, member.ID)
			former = append(former, models.DeletedTeamMember{TeamID: team.ID, UserID: member.UserID, Role: member.Role})
		}
		if !isOwner {
			return ErrOwnerRequired
		}
		if !isTeamName(&team, typedName) {
			return ErrTeamNameMismatch
		}
		if err := stopBilling(tx, team.ID); err != nil {
			return err
		}

		// PostgreSQL would do most of this by itself, but SQLite does not.
		if err := tx.Model(&models.SubdomainReservation{}).Where("team_id = ?", team.ID).Update("team_user_id", nil).Error; err != nil {
			return err
		}
		for _, held := range []any{&models.Connection{}, &models.TeamInvite{}, &models.TeamHandover{}} {
			if err := tx.Where("team_id = ?", team.ID).Delete(held).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("team_user_id IN ?", memberIDs).Delete(&models.CLILoginCode{}).Error; err != nil {
			return err
		}
		if err := tx.Create(&former).Error; err != nil {
			return err
		}
		if err := tx.Where("id IN ?", memberIDs).Delete(&models.TeamUser{}).Error; err != nil {
			return err
		}
		return tx.Model(&team).Update("deleted_at", time.Now().UTC()).Error
	})
}

// stopBilling makes sure that a team that is being deleted is never charged
// again. Its subscriptions have to be cancelled before.
func stopBilling(tx *gorm.DB, teamID uint) error {
	var subscriptions []models.Subscription
	if err := tx.Where("team_id = ?", teamID).Find(&subscriptions).Error; err != nil {
		return err
	}
	for i := range subscriptions {
		subscription := &subscriptions[i]
		if subscription.Status == "created" && time.Since(subscription.StatusAt) > unpaidSubscriptionLifetime {
			continue
		}
		if canCharge(subscription) {
			return ErrSubscriptionActive
		}
	}
	return nil
}

// Restore brings back a team that is still kept. Its members get new keys.
func (s *TeamService) Restore(ctx context.Context, slug string) (*models.Team, error) {
	var team models.Team
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Unscoped().Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("slug = ? AND deleted_at IS NOT NULL", slug).First(&team).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrTeamNotFound
		}
		if err != nil {
			return err
		}
		var former []models.DeletedTeamMember
		if err := tx.Where("team_id = ?", team.ID).Order("id").Find(&former).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Model(&team).Update("deleted_at", nil).Error; err != nil {
			return err
		}
		for _, member := range former {
			if err := tx.Create(&models.TeamUser{TeamID: team.ID, UserID: member.UserID, Role: member.Role}).Error; err != nil {
				return err
			}
		}
		return tx.Where("team_id = ?", team.ID).Delete(&models.DeletedTeamMember{}).Error
	})
	if err != nil {
		return nil, err
	}
	return &team, nil
}

// teamData is what goes with a team. Subscriptions and invoices are not in it,
// because payments have to stay on record.
var teamData = []any{
	&models.Connection{}, &models.CustomDomain{}, &models.SubdomainReservation{}, &models.TeamInvite{},
	&models.TeamDomain{}, &models.TeamRemoval{}, &models.TeamHandover{}, &models.AutoSignupDomain{}, &models.DeletedTeamMember{}, &models.TeamUser{},
	&models.UsageDaily{}, &models.UsageHourly{}, &models.UsageTeamDaily{},
	&models.TunnelLoginCode{},
}

// RemoveDeleted removes the data of teams that were deleted long enough ago.
func (s *TeamService) RemoveDeleted(ctx context.Context) error {
	expired := s.db.WithContext(ctx).Unscoped().Where("deleted_at < ?", time.Now().UTC().Add(-deletedTeamRetention)).
		Session(&gorm.Session{})
	var teamIDs []uint
	if err := expired.Model(&models.Team{}).Order("id").Pluck("id", &teamIDs).Error; err != nil {
		return err
	}
	var failed error
	for _, teamID := range teamIDs {
		err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			// Someone may restore the team meanwhile.
			err := tx.Unscoped().Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("deleted_at IS NOT NULL").First(&models.Team{}, teamID).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			for _, data := range teamData {
				if err := tx.Where("team_id = ?", teamID).Delete(data).Error; err != nil {
					return err
				}
			}
			return tx.Unscoped().Delete(&models.Team{}, teamID).Error
		})
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		log.Info("Removed a deleted team", "team_id", teamID)
	}
	return failed
}
