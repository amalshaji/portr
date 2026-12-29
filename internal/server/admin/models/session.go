package models

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

type Session struct {
	Model
	Timestamps
	UserID    uint      `gorm:"not null" json:"user_id"`
	User      User      `json:"user,omitempty"`
	Token     string    `gorm:"uniqueIndex;not null" json:"token"`
	ExpiresAt time.Time `gorm:"index" json:"expires_at"`
	// ProvedEmail is the address that this person could read mail at, at
	// ProvedAt. An emailed code or the provider that runs the mailbox shows it.
	ProvedEmail string     `gorm:"not null;default:''" json:"-"`
	ProvedAt    *time.Time `json:"-"`
}

// emailProofLifetime is how long a session can use what it proved.
const emailProofLifetime = time.Hour

func (s *Session) Prove(email string) {
	now := time.Now().UTC()
	s.ProvedEmail, s.ProvedAt = NormalizeEmail(email), &now
}

// Proves reports whether the address was recently shown to be this person's.
func (s *Session) Proves(email string) bool {
	return s.ProvedAt != nil && time.Since(*s.ProvedAt) < emailProofLifetime &&
		s.ProvedEmail != "" && s.ProvedEmail == NormalizeEmail(email)
}

func (Session) TableName() string {
	return "session"
}

func GenerateSessionToken() string {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		panic(err)
	}
	return hex.EncodeToString(bytes)
}

func NewSession(userID uint) *Session {
	return &Session{
		UserID:    userID,
		Token:     GenerateSessionToken(),
		ExpiresAt: time.Now().Add(7 * 24 * time.Hour),
	}
}

func (s *Session) IsExpired() bool {
	return time.Now().After(s.ExpiresAt)
}

func (s *Session) Extend() {
	s.ExpiresAt = time.Now().Add(7 * 24 * time.Hour)
}
