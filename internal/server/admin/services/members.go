package services

import (
	"context"
	"errors"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrMemberNotFound = errors.New("member not found")
	ErrOwnerFixed     = errors.New("the owner's role cannot be changed")
	ErrOwnRole        = errors.New("you cannot change your own role")
)

// ChangeRole makes a member an admin or an admin a member. The owner keeps
// their role, so a team cannot end up without one.
func (s *TeamUserService) ChangeRole(ctx context.Context, actorID, memberID uint, role string) (*models.TeamUser, error) {
	if !models.IsValidTeamRole(role) {
		return nil, ErrInvalidRole
	}

	var member models.TeamUser
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Both rows are locked in one order, so that two admins changing each
		// other wait instead of blocking one another.
		var rows []models.TeamUser
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("User").
			Where("id IN ?", []uint{actorID, memberID}).Order("id").Find(&rows).Error; err != nil {
			return err
		}
		var actor, target *models.TeamUser
		for i := range rows {
			if rows[i].ID == actorID {
				actor = &rows[i]
			}
			if rows[i].ID == memberID {
				target = &rows[i]
			}
		}

		if actor == nil || !actor.CanManageTeam() {
			return ErrAdminAccessRequired
		}
		if target == nil || target.TeamID != actor.TeamID {
			return ErrMemberNotFound
		}
		if target.IsOwner() {
			return ErrOwnerFixed
		}
		if target.ID == actor.ID {
			return ErrOwnRole
		}
		if target.User.IsSuperuser && !actor.User.IsSuperuser {
			return ErrSuperuserAccessRequired
		}

		if err := tx.Model(&models.TeamUser{}).Where("id = ?", target.ID).Update("role", role).Error; err != nil {
			return err
		}
		return tx.Preload("User.Identities").First(&member, target.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return &member, nil
}

// lockTeam makes changes to one team's people and domains wait for each other,
// so that a limit counted after it holds. It also waits for a deletion of the
// team that is under way. A transaction has to take it before it locks any
// invite or member, or two of them can wait for each other.
func lockTeam(tx *gorm.DB, teamID uint) error {
	err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Select("id").First(&models.Team{}, teamID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrTeamNotFound
	}
	return err
}

// addMember puts a user in a team, if its plan has room. Everyone who joins an
// existing team on a hosted server comes through here. Members keep the role
// they have.
func addMember(tx *gorm.DB, teamID, userID uint, role string) error {
	if err := lockTeam(tx, teamID); err != nil {
		return err
	}
	var members, already int64
	if err := tx.Model(&models.TeamUser{}).Where("team_id = ?", teamID).Count(&members).Error; err != nil {
		return err
	}
	if err := tx.Model(&models.TeamUser{}).Where("team_id = ? AND user_id = ?", teamID, userID).Count(&already).Error; err != nil {
		return err
	}
	if already == 0 {
		rules, err := teamrules.LoadOne(tx.Statement.Context, tx, teamID)
		if err != nil {
			return err
		}
		if err := rules.RefusePerson(members); err != nil {
			return err
		}
	}
	if err := removalsOf(tx.Where("team_id = ?", teamID), userID).Delete(&models.TeamRemoval{}).Error; err != nil {
		return err
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "team_id"}, {Name: "user_id"}},
		DoNothing: true,
	}).Create(&models.TeamUser{TeamID: teamID, UserID: userID, Role: role}).Error
}

// RememberRemoval keeps a removed member from joining again without an invite.
func RememberRemoval(tx *gorm.DB, teamID uint, user *models.User) error {
	return tx.Clauses(clause.OnConflict{DoNothing: true}).
		Create(&models.TeamRemoval{TeamID: teamID, UserID: user.ID, Email: models.NormalizeEmail(user.Email)}).Error
}

// removalsOf limits a query to the removals of a user or of their address.
func removalsOf(db *gorm.DB, userID uint) *gorm.DB {
	return db.Where(`(team_removal.user_id = ? OR team_removal.email = (SELECT LOWER("user".email) FROM "user" WHERE "user".id = ?))`, userID, userID)
}
