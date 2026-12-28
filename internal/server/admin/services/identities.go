package services

import (
	"errors"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

var (
	// ErrOtherAccountConnected means that the user already signs in with a
	// different account of the same provider.
	ErrOtherAccountConnected = errors.New("another account of this provider is connected")
	// ErrAccountTaken means that the provider account belongs to another user.
	ErrAccountTaken = errors.New("account is connected to another user")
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
