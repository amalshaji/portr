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
	ErrEmailTaken    = errors.New("another account has this address")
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
		AttemptHash: hashSecret(attempt),
		Email:       account.Email,
		ExpiresAt:   time.Now().UTC().Add(LoginCodeLifetime),
		Account:     account,
	}).Error
}

// Find returns what an attempt is for, or ErrLoginCodeGone.
func (s *LoginCodeService) Find(ctx context.Context, attempt string) (*models.LoginCode, error) {
	var loginCode models.LoginCode
	err := s.db.WithContext(ctx).
		Where("attempt_hash = ? AND user_id IS NULL AND expires_at > ?", hashSecret(attempt), time.Now().UTC()).
		First(&loginCode).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrLoginCodeGone
	}
	return &loginCode, err
}

// FindEmailChange returns the address that the user's code was sent to.
func (s *LoginCodeService) FindEmailChange(ctx context.Context, userID uint, attempt string) (string, error) {
	var loginCode models.LoginCode
	err := s.db.WithContext(ctx).
		Where("attempt_hash = ? AND user_id = ? AND expires_at > ?", hashSecret(attempt), userID, time.Now().UTC()).
		First(&loginCode).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrLoginCodeGone
	}
	return loginCode.Email, err
}

// Create makes a code for the address. The attempt is a secret for the browser
// that asked. A code that the browser asked for earlier stops working. account
// is connected when the code is entered.
func (s *LoginCodeService) Create(ctx context.Context, email, previousAttempt string, account models.ProviderAccount) (attempt, code string, err error) {
	return s.create(ctx, models.LoginCode{Email: email, Account: account}, previousAttempt)
}

// CreateEmailChange makes a code that shows that the user can read mail at a
// new address.
func (s *LoginCodeService) CreateEmailChange(ctx context.Context, userID uint, email, previousAttempt string) (attempt, code string, err error) {
	return s.create(ctx, models.LoginCode{Email: email, UserID: &userID}, previousAttempt)
}

func (s *LoginCodeService) create(ctx context.Context, loginCode models.LoginCode, previousAttempt string) (attempt, code string, err error) {
	number, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", "", err
	}
	code = fmt.Sprintf("%06d", number)
	attempt = rand.Text()

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("attempt_hash = ?", hashSecret(previousAttempt)).Delete(&models.LoginCode{}).Error; err != nil {
			return err
		}
		loginCode.AttemptHash = hashSecret(attempt)
		loginCode.Email = models.NormalizeEmail(loginCode.Email)
		loginCode.CodeHash = hashLoginCode(attempt, code)
		loginCode.ExpiresAt = time.Now().UTC().Add(LoginCodeLifetime)
		return tx.Create(&loginCode).Error
	})
	return attempt, code, err
}

// Unsend drops a code that could not be emailed. The account keeps waiting.
func (s *LoginCodeService) Unsend(ctx context.Context, attempt string) error {
	return s.db.WithContext(ctx).Model(&models.LoginCode{}).Where("attempt_hash = ?", hashSecret(attempt)).Update("code_hash", "").Error
}

// SignIn uses up the code and returns the account with its address, which it
// creates when there is none. It also connects the account that is waiting.
func (s *LoginCodeService) SignIn(ctx context.Context, attempt, code string) (*models.User, error) {
	var user *models.User
	err := s.use(ctx, attempt, code, "user_id IS NULL", nil, func(tx *gorm.DB, loginCode *models.LoginCode) (err error) {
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

// ChangeEmail uses up the code and gives the user the address it was sent to.
func (s *LoginCodeService) ChangeEmail(ctx context.Context, userID uint, attempt, code string) (email string, err error) {
	err = s.use(ctx, attempt, code, "user_id = ?", []any{userID}, func(tx *gorm.DB, loginCode *models.LoginCode) error {
		email = loginCode.Email
		var taken int64
		if err := tx.Model(&models.User{}).Where("LOWER(email) = ? AND id <> ?", email, userID).Count(&taken).Error; err != nil {
			return err
		}
		if taken > 0 {
			return ErrEmailTaken
		}
		err := tx.Model(&models.User{}).Where("id = ?", userID).Update("email", email).Error
		// Someone else may have signed up with it at this moment.
		if isConstraintError(err, "unique constraint") {
			return ErrEmailTaken
		}
		return err
	})
	return email, err
}

// use checks a code within the given scope. When it is right, it runs apply and
// deletes the code together.
func (s *LoginCodeService) use(ctx context.Context, attempt, code, scope string, args []any, apply func(*gorm.DB, *models.LoginCode) error) error {
	db := s.db.WithContext(ctx)
	// Counting the try before looking at the code keeps parallel guesses within
	// the limit.
	counted := db.Model(&models.LoginCode{}).
		Where("attempt_hash = ? AND code_hash <> '' AND tries < ? AND expires_at > ?", hashSecret(attempt), loginCodeTries, time.Now().UTC()).
		Where(scope, args...).
		Update("tries", gorm.Expr("tries + 1"))
	if counted.Error != nil {
		return counted.Error
	}
	if counted.RowsAffected == 0 {
		return ErrLoginCodeGone
	}

	var loginCode models.LoginCode
	err := db.Where("attempt_hash = ?", hashSecret(attempt)).First(&loginCode).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrLoginCodeGone
	}
	if err != nil {
		return err
	}
	if !hmac.Equal([]byte(loginCode.CodeHash), []byte(hashLoginCode(attempt, code))) {
		if loginCode.Tries >= loginCodeTries {
			return ErrLoginCodeGone
		}
		return ErrLoginCodeWrong
	}

	return db.Transaction(func(tx *gorm.DB) error {
		// Only one of two requests with the right code deletes the row.
		used := tx.Delete(&models.LoginCode{}, loginCode.ID)
		if used.Error != nil {
			return used.Error
		}
		if used.RowsAffected == 0 {
			return ErrLoginCodeGone
		}
		return apply(tx, &loginCode)
	})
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

func hashSecret(attempt string) string {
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
