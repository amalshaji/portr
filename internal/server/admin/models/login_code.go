package models

import "time"

// LoginCode is an emailed code that someone can sign in with once. The browser
// that asked for it holds the secret behind AttemptHash, so a code cannot be
// tried from anywhere else.
type LoginCode struct {
	Model
	AttemptHash string    `gorm:"uniqueIndex;not null"`
	Email       string    `gorm:"not null"`
	CodeHash    string    `gorm:"not null"`
	Tries       int       `gorm:"not null;default:0"`
	ExpiresAt   time.Time `gorm:"index;not null"`
}

func (LoginCode) TableName() string {
	return "login_code"
}
