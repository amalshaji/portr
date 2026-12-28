package services

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	LoginCodeLifetime = 10 * time.Minute
	loginCodeTries    = 5
)

var (
	ErrLoginCodeWrong = errors.New("login code is wrong")
	// ErrLoginCodeGone covers used, replaced and expired codes, and codes with
	// no tries left.
	ErrLoginCodeGone = errors.New("login code no longer works")
)

type LoginCodeService struct {
	db *gorm.DB
}

func NewLoginCodeService(db *gorm.DB) *LoginCodeService {
	return &LoginCodeService{db: db}
}

// BeginConnect remembers a provider account that is not connected to anyone
// yet. It is connected once an emailed code shows whose it is.
func (s *LoginCodeService) BeginConnect(ctx context.Context, account models.ProviderAccount) (attempt string, err error) {
	attempt = rand.Text()
	return attempt, s.db.WithContext(ctx).Create(&models.LoginCode{
		AttemptHash: hashAttempt(attempt),
		Email:       account.Email,
		ExpiresAt:   time.Now().UTC().Add(LoginCodeLifetime),
		Account:     account,
	}).Error
}

// Find returns what an attempt is for, or ErrLoginCodeGone.
func (s *LoginCodeService) Find(ctx context.Context, attempt string) (*models.LoginCode, error) {
	var loginCode models.LoginCode
	err := s.db.WithContext(ctx).
		Where("attempt_hash = ? AND expires_at > ?", hashAttempt(attempt), time.Now().UTC()).
		First(&loginCode).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrLoginCodeGone
	}
	return &loginCode, err
}

// Create makes a code for the address. The attempt is a secret for the browser
// that asked. A code that the browser asked for earlier stops working. account
// is connected when the code is entered.
func (s *LoginCodeService) Create(ctx context.Context, email, previousAttempt string, account models.ProviderAccount) (attempt, code string, err error) {
	number, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", "", err
	}
	code = fmt.Sprintf("%06d", number)
	attempt = rand.Text()

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("attempt_hash = ?", hashAttempt(previousAttempt)).Delete(&models.LoginCode{}).Error; err != nil {
			return err
		}
		return tx.Create(&models.LoginCode{
			AttemptHash: hashAttempt(attempt),
			Email:       models.NormalizeEmail(email),
			CodeHash:    hashLoginCode(attempt, code),
			ExpiresAt:   time.Now().UTC().Add(LoginCodeLifetime),
			Account:     account,
		}).Error
	})
	return attempt, code, err
}

// Unsend drops a code that could not be emailed. The account keeps waiting.
func (s *LoginCodeService) Unsend(ctx context.Context, attempt string) error {
	return s.db.WithContext(ctx).Model(&models.LoginCode{}).Where("attempt_hash = ?", hashAttempt(attempt)).Update("code_hash", "").Error
}

// SignIn uses up the code and returns the account with its address, which it
// creates when there is none. It also connects the account that is waiting.
func (s *LoginCodeService) SignIn(ctx context.Context, attempt, code string) (*models.User, error) {
	// Counting the try before looking at the code keeps parallel guesses within
	// the limit.
	counted := s.usable(ctx, attempt).Model(&models.LoginCode{}).Update("tries", gorm.Expr("tries + 1"))
	if counted.Error != nil {
		return nil, counted.Error
	}
	if counted.RowsAffected == 0 {
		return nil, ErrLoginCodeGone
	}

	var loginCode models.LoginCode
	err := s.db.WithContext(ctx).Where("attempt_hash = ?", hashAttempt(attempt)).First(&loginCode).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrLoginCodeGone
	}
	if err != nil {
		return nil, err
	}
	if !hmac.Equal([]byte(loginCode.CodeHash), []byte(hashLoginCode(attempt, code))) {
		if loginCode.Tries >= loginCodeTries {
			return nil, ErrLoginCodeGone
		}
		return nil, ErrLoginCodeWrong
	}

	var user *models.User
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Only one of two requests with the right code deletes the row.
		used := tx.Delete(&models.LoginCode{}, loginCode.ID)
		if used.Error != nil {
			return used.Error
		}
		if used.RowsAffected == 0 {
			return ErrLoginCodeGone
		}
		user, err = findOrCreateUser(tx, loginCode.Email)
		if err != nil || loginCode.Account.ID == "" {
			return err
		}
		return connectAccount(tx, user.ID, loginCode.Account)
	})
	if err != nil {
		return nil, err
	}
	return user, nil
}

func (s *LoginCodeService) usable(ctx context.Context, attempt string) *gorm.DB {
	return s.db.WithContext(ctx).
		Where("attempt_hash = ? AND code_hash <> '' AND tries < ? AND expires_at > ?", hashAttempt(attempt), loginCodeTries, time.Now().UTC())
}

func findOrCreateUser(tx *gorm.DB, email string) (*models.User, error) {
	var user models.User
	err := tx.Where("LOWER(email) = ?", email).First(&user).Error
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return &user, err
	}
	// The same person may be signing up in another browser at this moment.
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.User{Email: email}).Error; err != nil {
		return nil, err
	}
	return &user, tx.Where("LOWER(email) = ?", email).First(&user).Error
}

func hashAttempt(attempt string) string {
	sum := sha256.Sum256([]byte(attempt))
	return hex.EncodeToString(sum[:])
}

// hashLoginCode needs the attempt, which is not stored, so the code cannot be
// worked out from the database.
func hashLoginCode(attempt, code string) string {
	mac := hmac.New(sha256.New, []byte(attempt))
	mac.Write([]byte(code))
	return hex.EncodeToString(mac.Sum(nil))
}
