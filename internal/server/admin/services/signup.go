package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
)

const (
	signupTokenTTL = time.Hour
	// Anyone can type any address into the signup form, so limit how much mail
	// one address can be sent.
	signupResendDelay = time.Minute
	signupHourlyLimit = 5

	MinPasswordLength = 8
)

var (
	ErrEmailNotSent         = errors.New("email could not be sent")
	ErrSignupLinkInvalid    = errors.New("signup link is invalid or expired")
	ErrAccountAlreadyExists = errors.New("account already exists")
	ErrPasswordTooShort     = errors.New("password is too short")
)

// SignupService creates accounts by email on hosted servers. The account is
// only created once the emailed link is opened, so nobody can hold a password
// for an address they do not control.
type SignupService struct {
	db      *gorm.DB
	mailer  Mailer
	baseURL string
}

func NewSignupService(db *gorm.DB, mailer Mailer, baseURL string) *SignupService {
	return &SignupService{db: db, mailer: mailer, baseURL: baseURL}
}

// Start emails a signup link. The caller learns nothing about whether the
// address already has an account; only the inbox owner is told.
func (s *SignupService) Start(ctx context.Context, email string) error {
	email = models.NormalizeEmail(email)
	if !models.IsValidEmail(email) {
		return ErrInvalidEmail
	}
	db := s.db.WithContext(ctx)

	limited, err := s.sendingLimited(db, email)
	if err != nil {
		return err
	}
	if limited {
		log.Info("Signup email skipped, the address was emailed recently")
		return nil
	}

	var accounts int64
	if err := db.Model(&models.User{}).Where("LOWER(email) = ?", email).Count(&accounts).Error; err != nil {
		return err
	}

	purpose := models.EmailTokenSignup
	if accounts > 0 {
		purpose = models.EmailTokenSignupNotice
	}
	record, token := models.NewEmailToken(email, purpose, signupTokenTTL)
	if err := db.Create(record).Error; err != nil {
		return err
	}

	subject := "Finish signing up for Portr"
	// The token is in the fragment, which browsers do not send to servers, so it
	// stays out of access logs.
	body := fmt.Sprintf("Open this link to set a password and finish creating your Portr account:\n\n%s/signup/complete#token=%s\n\nThe link works once and expires in 1 hour. If you did not ask for this, ignore this email.\n", s.baseURL, token)
	if accounts > 0 {
		subject = "You already have a Portr account"
		body = fmt.Sprintf("Someone tried to sign up for Portr with this address, which already has an account.\n\nSign in here:\n\n%s/\n\nIf this was not you, ignore this email.\n", s.baseURL)
	}

	if err := s.mailer.Send(ctx, email, subject, body); err != nil {
		log.Error("Failed to send signup email", "error", err)
		// Let the person try again straight away.
		if err := db.Delete(record).Error; err != nil {
			log.Error("Failed to discard unsent signup link", "error", err)
		}
		return ErrEmailNotSent
	}
	return nil
}

func (s *SignupService) sendingLimited(db *gorm.DB, email string) (bool, error) {
	var sentAt []time.Time
	if err := db.Model(&models.EmailToken{}).
		Where("email = ? AND created_at > ?", email, time.Now().Add(-time.Hour)).
		Order("created_at DESC").Pluck("created_at", &sentAt).Error; err != nil {
		return false, err
	}
	if len(sentAt) == 0 {
		return false, nil
	}
	return len(sentAt) >= signupHourlyLimit || time.Since(sentAt[0]) < signupResendDelay, nil
}

// Complete redeems a signup link and creates the account.
func (s *SignupService) Complete(ctx context.Context, token, password string) (*models.User, error) {
	if len(password) < MinPasswordLength {
		return nil, ErrPasswordTooShort
	}
	hash := models.HashEmailToken(token)
	redeemable := func(db *gorm.DB) *gorm.DB {
		return db.Where("token_hash = ? AND purpose = ? AND used_at IS NULL AND expires_at > ?",
			hash, models.EmailTokenSignup, time.Now())
	}

	// Look the link up before hashing, which is slow by design, so made-up
	// tokens are cheap to reject.
	var record models.EmailToken
	if err := redeemable(s.db.WithContext(ctx)).First(&record).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSignupLinkInvalid
		}
		return nil, err
	}

	user := &models.User{Email: record.Email}
	if err := user.SetPassword(password); err != nil {
		return nil, err
	}

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		claim := redeemable(tx.Model(&models.EmailToken{})).Update("used_at", time.Now())
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected == 0 {
			return ErrSignupLinkInvalid
		}

		// The person may have signed up with GitHub since asking for the link.
		var accounts int64
		if err := tx.Model(&models.User{}).Where("LOWER(email) = ?", record.Email).Count(&accounts).Error; err != nil {
			return err
		}
		if accounts > 0 {
			return ErrAccountAlreadyExists
		}
		return tx.Create(user).Error
	})
	if err != nil {
		return nil, err
	}
	return user, nil
}
