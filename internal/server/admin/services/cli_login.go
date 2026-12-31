package services

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"errors"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

const cliLoginCodeLifetime = time.Minute

// ErrCLILoginCodeInvalid covers wrong, used and expired codes, and codes that
// were made for another command line.
var ErrCLILoginCodeInvalid = errors.New("command line login code is not valid")

type CLILoginService struct {
	db *gorm.DB
}

func NewCLILoginService(db *gorm.DB) *CLILoginService {
	return &CLILoginService{db: db}
}

// Authorize makes a code that connects a computer to the user's team.
// secretHash is the SHA-256 of a secret that only its command line knows.
func (s *CLILoginService) Authorize(ctx context.Context, userID uint, teamSlug, secretHash string) (string, error) {
	var teamUser models.TeamUser
	err := s.db.WithContext(ctx).
		Joins("JOIN team ON team.id = team_users.team_id").
		Where("team.slug = ? AND team_users.user_id = ?", teamSlug, userID).
		First(&teamUser).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrTeamNotFound
	}
	if err != nil {
		return "", err
	}
	code := rand.Text()
	return code, s.db.WithContext(ctx).Create(&models.CLILoginCode{
		CodeHash:   hashSecret(code),
		SecretHash: secretHash,
		TeamUserID: teamUser.ID,
		ExpiresAt:  time.Now().UTC().Add(cliLoginCodeLifetime),
	}).Error
}

// Exchange uses up the code and returns the membership whose key the command
// line may have. A wrong secret uses up the code too.
func (s *CLILoginService) Exchange(ctx context.Context, code, secret string) (*models.TeamUser, error) {
	db := s.db.WithContext(ctx)
	var loginCode models.CLILoginCode
	err := db.Where("code_hash = ? AND expires_at > ?", hashSecret(code), time.Now().UTC()).First(&loginCode).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCLILoginCodeInvalid
	}
	if err != nil {
		return nil, err
	}
	// Only one of several requests with the code deletes the row.
	used := db.Delete(&models.CLILoginCode{}, loginCode.ID)
	if used.Error != nil {
		return nil, used.Error
	}
	if used.RowsAffected == 0 || !hmac.Equal([]byte(hashSecret(secret)), []byte(loginCode.SecretHash)) {
		return nil, ErrCLILoginCodeInvalid
	}

	var teamUser models.TeamUser
	err = db.Preload("Team").First(&teamUser, loginCode.TeamUserID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCLILoginCodeInvalid
	}
	return &teamUser, err
}
