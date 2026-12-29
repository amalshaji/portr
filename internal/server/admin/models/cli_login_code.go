package models

import "time"

// CLILoginCode lets the command line that holds the secret behind SecretHash
// collect a member's key once.
type CLILoginCode struct {
	Model
	CodeHash   string    `gorm:"uniqueIndex;not null"`
	SecretHash string    `gorm:"not null"`
	TeamUserID uint      `gorm:"not null"`
	TeamUser   TeamUser  `gorm:"constraint:OnDelete:CASCADE"`
	ExpiresAt  time.Time `gorm:"index;not null"`
}

func (CLILoginCode) TableName() string {
	return "cli_login_code"
}
