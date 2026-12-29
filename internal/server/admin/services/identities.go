package services

import (
	"context"
	"errors"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	// ErrOtherAccountConnected means that the user already signs in with a
	// different account of the same provider.
	ErrOtherAccountConnected = errors.New("another account of this provider is connected")
	// ErrAccountTaken means that the provider account belongs to another user.
	ErrAccountTaken        = errors.New("account is connected to another user")
	ErrAccountNotConnected = errors.New("account is not connected")
	// ErrLastAccount means that the user could not sign in any more.
	ErrLastAccount = errors.New("this is the only way to sign in")
)

// FindUserByAccount returns the user that a provider account is connected to,
// or gorm.ErrRecordNotFound.
func FindUserByAccount(db *gorm.DB, account models.ProviderAccount) (*models.User, error) {
	var user models.User
	err := db.Joins(`JOIN "user_identity" ON "user_identity"."user_id" = "user"."id"`).
		Where(`"user_identity"."provider" = ? AND "user_identity"."provider_user_id" = ?`, account.Provider, account.ID).
		First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// HasOtherAccount reports whether the user signs in with a different account of
// the same provider.
func HasOtherAccount(db *gorm.DB, userID uint, account models.ProviderAccount) (bool, error) {
	var count int64
	err := db.Model(&models.UserIdentity{}).
		Where("user_id = ? AND provider = ? AND provider_user_id <> ?", userID, account.Provider, account.ID).
		Count(&count).Error
	return count > 0, err
}

// connectAccount lets the user sign in with a provider account from now on.
func connectAccount(tx *gorm.DB, userID uint, account models.ProviderAccount) error {
	owner, err := FindUserByAccount(tx, account)
	switch {
	case err == nil && owner.ID == userID:
		return nil
	case err == nil:
		return ErrAccountTaken
	case !errors.Is(err, gorm.ErrRecordNotFound):
		return err
	}

	other, err := HasOtherAccount(tx, userID, account)
	if err != nil {
		return err
	}
	if other {
		return ErrOtherAccountConnected
	}
	return tx.Create(models.NewUserIdentity(userID, account)).Error
}

// ConnectAccount lets a signed-in user sign in with a provider account too.
func ConnectAccount(ctx context.Context, db *gorm.DB, userID uint, account models.ProviderAccount) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return connectAccount(tx, userID, account)
	})
}

// DisconnectAccount removes a way to sign in, unless it is the last one. It
// also ends the user's other sessions, since someone else may have used it.
func DisconnectAccount(ctx context.Context, db *gorm.DB, userID uint, provider string, keepSessionID uint, passwordsWork bool) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The lock keeps two requests from removing the last two ways.
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Identities").First(&user, userID).Error; err != nil {
			return err
		}
		connected := false
		for _, identity := range user.Identities {
			connected = connected || identity.Provider == provider
		}
		if !connected {
			return ErrAccountNotConnected
		}
		if len(user.Identities) == 1 && !(passwordsWork && user.Password != nil) {
			return ErrLastAccount
		}
		if err := tx.Where("user_id = ? AND provider = ?", userID, provider).Delete(&models.UserIdentity{}).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ? AND id <> ?", userID, keepSessionID).Delete(&models.Session{}).Error
	})
}
