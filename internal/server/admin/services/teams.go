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
)

// reservedTeamSlugs would collide with the console's own pages, or pass a
// team's address off as part of Portr.
var reservedTeamSlugs = []string{
	"about", "abuse", "account", "admin", "api", "app", "assets", "auth",
	"billing", "blog", "cli", "dashboard", "docs", "help", "invite", "legal", "link-account", "login",
	"logout", "new-team", "official", "portr", "pricing", "privacy", "security",
	"settings", "signup", "staff", "static", "status", "support", "terms", "www",
}

type TeamService struct {
	db     *gorm.DB
	hosted bool
}

func NewTeamService(db *gorm.DB, hosted bool) *TeamService {
	return &TeamService{db: db, hosted: hosted}
}

// Create makes a team with the user as its first member. On hosted servers the
// creator owns the team, and a name that is already used gets its own slug. On
// self-hosted servers names are unique and the creator is an admin.
func (s *TeamService) Create(ctx context.Context, userID uint, name string) (*models.Team, error) {
	if !s.hosted {
		return s.createWithUniqueName(ctx, userID, name)
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return nil, ErrTeamNameRequired
	}
	if utf8.RuneCountInString(name) > maxTeamNameLength {
		return nil, ErrTeamNameTooLong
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

	var err error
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
