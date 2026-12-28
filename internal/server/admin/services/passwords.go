package services

import (
	"crypto/rand"
	"encoding/hex"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

func GenerateRandomPassword() (string, error) {
	bytes := make([]byte, 8)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

// ChangePassword saves a new password and signs the person out everywhere,
// except in the session keepSessionID. Pass 0 to end every session.
func ChangePassword(db *gorm.DB, user *models.User, password string, keepSessionID uint) error {
	if err := user.SetPassword(password); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.User{}).Where("id = ?", user.ID).Update("password", user.Password).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ? AND id <> ?", user.ID, keepSessionID).Delete(&models.Session{}).Error
	})
}
