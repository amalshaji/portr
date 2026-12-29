package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

const (
	maxTeamNameLength = 64
	maxTeamSlugLength = 48
	teamSlugAttempts  = 5
)

var (
	ErrTeamNameRequired = errors.New("team name is required")
	ErrTeamNameTooLong  = errors.New("team name is too long")
	ErrTeamNameTaken    = errors.New("team name is taken")
	ErrTeamSlugInvalid  = errors.New("team URL is not usable")
	ErrTeamSlugTaken    = errors.New("team URL is taken")
)

// reservedTeamSlugs would collide with the console's own pages, or pass a
// team's address off as part of Portr.
var reservedTeamSlugs = []string{
	"about", "abuse", "account", "admin", "api", "app", "assets", "auth",
	"billing", "blog", "cli", "dashboard", "docs", "help", "invite", "legal", "link-account", "login",
	"logout", "new-team", "official", "portr", "pricing", "privacy", "report-abuse", "security",
	"settings", "signup", "staff", "static", "status", "support", "terms", "www",
}

type TeamService struct {
	db     *gorm.DB
	hosted bool
	// billing ends subscriptions. It is nil on servers without payments.
	billing *SubscriptionService
}

func NewTeamService(db *gorm.DB, hosted bool) *TeamService {
	return &TeamService{db: db, hosted: hosted}
}

// WithBilling makes deleting and suspending a team end its payments too.
func (s *TeamService) WithBilling(billing *SubscriptionService) *TeamService {
	s.billing = billing
	return s
}

// Create makes a team with the user as its first member. On hosted servers the
// creator owns the team and may choose its slug. Without a choice it follows the
// name, and a name that is already used gets its own slug. On self-hosted servers
// names are unique, the slug always follows the name and the creator is an admin.
func (s *TeamService) Create(ctx context.Context, userID uint, name, chosenSlug string) (*models.Team, error) {
	if !s.hosted {
		return s.createWithUniqueName(ctx, userID, name)
	}

	name, err := cleanTeamName(name)
	if err != nil {
		return nil, err
	}
	suspended, err := s.ownsSuspendedTeam(ctx, userID)
	if err != nil {
		return nil, err
	}
	if suspended {
		return nil, ErrOwnsSuspendedTeam
	}

	if chosenSlug != "" {
		if chosenSlug != models.MakeSlug(chosenSlug) || len(chosenSlug) > maxTeamSlugLength {
			return nil, ErrTeamSlugInvalid
		}
		if slices.Contains(reservedTeamSlugs, chosenSlug) {
			return nil, ErrTeamSlugTaken
		}
		team, err := s.create(ctx, &models.Team{Name: name, Slug: chosenSlug}, userID, models.RoleOwner)
		if isTeamConflict(err, "slug") {
			return nil, ErrTeamSlugTaken
		}
		return team, err
	}

	base := models.MakeSlug(name)
	if len(base) > maxTeamSlugLength {
		base = strings.Trim(base[:maxTeamSlugLength], "-")
	}
	slug := base
	if base == "" {
		base = "team"
	}
	if slug == "" || slices.Contains(reservedTeamSlugs, slug) {
		slug = slugWithSuffix(base)
	}

	for range teamSlugAttempts {
		var team *models.Team
		team, err = s.create(ctx, &models.Team{Name: name, Slug: slug}, userID, models.RoleOwner)
		if err == nil {
			return team, nil
		}
		if !isTeamConflict(err, "slug") {
			break
		}
		slug = slugWithSuffix(base)
	}
	if isTeamConflict(err, "name") {
		return nil, ErrTeamNameTaken
	}
	return nil, err
}

func cleanTeamName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", ErrTeamNameRequired
	}
	if utf8.RuneCountInString(name) > maxTeamNameLength {
		return "", ErrTeamNameTooLong
	}
	return name, nil
}

// Rename changes the name only. The slug stays, so links and client configs
// keep working. Names stay unique on self-hosted servers.
func (s *TeamService) Rename(ctx context.Context, team *models.Team, name string) error {
	name, err := cleanTeamName(name)
	if err != nil {
		return err
	}
	db := s.db.WithContext(ctx)
	if !s.hosted {
		var existing int64
		if err := db.Model(&models.Team{}).Where("name = ? AND id <> ?", name, team.ID).Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return ErrTeamNameTaken
		}
	}
	if err := db.Model(&models.Team{}).Where("id = ?", team.ID).Update("name", name).Error; err != nil {
		if isTeamConflict(err, "name") {
			return ErrTeamNameTaken
		}
		return err
	}
	team.Name = name
	return nil
}

func (s *TeamService) createWithUniqueName(ctx context.Context, userID uint, name string) (*models.Team, error) {
	var existing int64
	if err := s.db.WithContext(ctx).Model(&models.Team{}).Where("name = ?", name).Count(&existing).Error; err != nil {
		return nil, err
	}
	if existing > 0 {
		return nil, ErrTeamNameTaken
	}
	team, err := s.create(ctx, &models.Team{Name: name}, userID, models.RoleAdmin)
	if isTeamConflict(err, "name") || isTeamConflict(err, "slug") {
		return nil, ErrTeamNameTaken
	}
	return team, err
}

func (s *TeamService) create(ctx context.Context, team *models.Team, userID uint, role string) (*models.Team, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(team).Error; err != nil {
			return err
		}
		return tx.Create(&models.TeamUser{UserID: userID, TeamID: team.ID, Role: role}).Error
	})
	if err != nil {
		return nil, err
	}
	return team, nil
}

// isTeamConflict matches the unique constraint errors of SQLite
// ("team.slug") and PostgreSQL ("team_slug_key").
func isTeamConflict(err error, column string) bool {
	return isConstraintError(err, "UNIQUE constraint failed: team."+column) ||
		isConstraintError(err, "team_"+column+"_key")
}

func slugWithSuffix(base string) string {
	bytes := make([]byte, 3)
	if _, err := rand.Read(bytes); err != nil {
		panic(err)
	}
	return base + "-" + hex.EncodeToString(bytes)
}
