package services

import (
	"context"
	"errors"
	"strings"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrInvalidEmail            = errors.New("invalid email")
	ErrInvalidRole             = errors.New("invalid team role")
	ErrTeamNotFound            = errors.New("team not found")
	ErrAdminAccessRequired     = errors.New("admin access required")
	ErrSuperuserAccessRequired = errors.New("superuser access required")
	ErrUserAlreadyInTeam       = errors.New("user is already in team")
)

type TeamUserService struct {
	db *gorm.DB
}

type InviteUserInput struct {
	Email        string
	TeamSlug     string
	Role         string
	SetSuperuser bool
}

type InviteUserResult struct {
	TeamUser models.TeamUser
	Password string
}

func NewTeamUserService(db *gorm.DB) *TeamUserService {
	return &TeamUserService{db: db}
}

func (s *TeamUserService) Invite(ctx context.Context, actorTeamUserID uint, input InviteUserInput) (*InviteUserResult, error) {
	input.Email = models.NormalizeEmail(input.Email)
	input.TeamSlug = strings.TrimSpace(input.TeamSlug)
	input.Role = strings.TrimSpace(input.Role)
	if input.TeamSlug == "" {
		input.TeamSlug = models.DefaultTeamSlug
	}
	if input.Role == "" {
		input.Role = models.RoleMember
	}
	if !models.IsValidEmail(input.Email) {
		return nil, ErrInvalidEmail
	}
	if !models.IsValidTeamRole(input.Role) {
		return nil, ErrInvalidRole
	}

	// Hashing takes a while, and the transaction below keeps other writers waiting
	// on SQLite. So it happens first, even if the password turns out unused.
	password, err := GenerateRandomPassword()
	if err != nil {
		return nil, err
	}
	newUser := models.User{Email: input.Email, IsSuperuser: input.SetSuperuser}
	if err := newUser.SetPassword(password); err != nil {
		return nil, err
	}

	result := &InviteUserResult{}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		actor, err := inviteActor(tx, actorTeamUserID)
		if err != nil {
			return err
		}

		var team models.Team
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("slug = ?", input.TeamSlug).First(&team).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTeamNotFound
			}
			return err
		}
		if !actor.User.IsSuperuser && (actor.TeamID != team.ID || !actor.IsAdmin()) {
			return ErrAdminAccessRequired
		}
		if input.SetSuperuser && !actor.User.IsSuperuser {
			return ErrSuperuserAccessRequired
		}

		settings, err := autoSignupSettingsForUpdate(tx)
		if err != nil {
			return err
		}

		// They sign in with GitHub instead.
		if settings.AutoSignupEnabled {
			newUser.Password = nil
		}

		user, created, err := findOrCreateInvitedUser(tx, newUser)
		if err != nil {
			return err
		}
		if created && newUser.Password != nil {
			result.Password = password
		}

		teamUser := models.TeamUser{UserID: user.ID, TeamID: team.ID, Role: input.Role}
		createResult := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "team_id"}, {Name: "user_id"}},
			DoNothing: true,
		}).Create(&teamUser)
		if createResult.Error != nil {
			return createResult.Error
		}
		if createResult.RowsAffected == 0 {
			return ErrUserAlreadyInTeam
		}
		if err := tx.Preload("User").Preload("User.Identities").Preload("Team").First(&teamUser, teamUser.ID).Error; err != nil {
			return err
		}

		result.TeamUser = teamUser
		return nil
	})
	if err != nil {
		return nil, err
	}

	return result, nil
}

func inviteActor(tx *gorm.DB, teamUserID uint) (*models.TeamUser, error) {
	var actor models.TeamUser
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&actor, teamUserID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAdminAccessRequired
		}
		return nil, err
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&actor.User, actor.UserID).Error; err != nil {
		return nil, err
	}
	return &actor, nil
}

// findOrCreateInvitedUser returns the account with newUser's email, and whether
// it had to be created.
func findOrCreateInvitedUser(tx *gorm.DB, newUser models.User) (*models.User, bool, error) {
	var user models.User
	err := tx.Where("LOWER(email) = ?", newUser.Email).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		created := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "email"}},
			DoNothing: true,
		}).Create(&newUser)
		if created.Error != nil {
			return nil, false, created.Error
		}
		if created.RowsAffected > 0 {
			return &newUser, true, nil
		}
		err = tx.Where("LOWER(email) = ?", newUser.Email).First(&user).Error
	}
	if err != nil {
		return nil, false, err
	}
	if newUser.IsSuperuser && !user.IsSuperuser {
		user.IsSuperuser = true
		if err := tx.Save(&user).Error; err != nil {
			return nil, false, err
		}
	}
	return &user, false, nil
}
