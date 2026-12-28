package models

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"time"
)

const (
	// EmailTokenSignup proves that the holder can read the address's inbox.
	EmailTokenSignup = "signup"
	// EmailTokenSignupNotice records an "already registered" email. It cannot be
	// redeemed and only counts towards the sending limits.
	EmailTokenSignupNotice = "signup_notice"
)

// EmailToken is a single-use link sent by email. Only a hash is stored, so the
// table cannot be used to take over an address.
type EmailToken struct {
	Model
	Timestamps
	Email     string    `gorm:"index;not null"`
	Purpose   string    `gorm:"not null"`
	TokenHash string    `gorm:"uniqueIndex;not null"`
	ExpiresAt time.Time `gorm:"index;not null"`
	UsedAt    *time.Time
}

func (EmailToken) TableName() string {
	return "email_token"
}

func HashEmailToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// NewEmailToken returns the record to store and the secret to send.
func NewEmailToken(email, purpose string, ttl time.Duration) (*EmailToken, string) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		panic(err)
	}
	token := hex.EncodeToString(bytes)
	return &EmailToken{
		Email:     NormalizeEmail(email),
		Purpose:   purpose,
		TokenHash: HashEmailToken(token),
		ExpiresAt: time.Now().Add(ttl),
	}, token
}
