package models

import "time"

// LoginCode is an emailed code that someone can sign in with once. The browser
// that asked for it holds the secret behind AttemptHash, so a code cannot be
// tried from anywhere else. CodeHash is empty until a code is sent.
type LoginCode struct {
	Model
	AttemptHash string    `gorm:"uniqueIndex;not null"`
	Email       string    `gorm:"not null"`
	CodeHash    string    `gorm:"not null"`
	Tries       int       `gorm:"not null;default:0"`
	ExpiresAt   time.Time `gorm:"index;not null"`
	// UserID is set on a code that changes the address of a signed-in user to
	// Email. Such a code cannot sign anyone in.
	UserID *uint
	// Account is connected to the user once the code is entered.
	Account ProviderAccount `gorm:"embedded;embeddedPrefix:account_"`
}

func (LoginCode) TableName() string {
	return "login_code"
}
