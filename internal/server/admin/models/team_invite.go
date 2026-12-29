package models

import "time"

// TeamInvite is an invite that nobody has accepted yet. Accepting or cancelling
// deletes it, which also disables the emailed link.
type TeamInvite struct {
	Model
	Timestamps
	TeamID      uint   `gorm:"not null;uniqueIndex:idx_team_invite_team_email,priority:1"`
	Team        Team   `gorm:"constraint:OnDelete:CASCADE"`
	Email       string `gorm:"not null;uniqueIndex:idx_team_invite_team_email,priority:2"`
	Role        string `gorm:"not null"`
	InvitedByID *uint
	InvitedBy   *User     `gorm:"constraint:OnDelete:SET NULL"`
	TokenHash   string    `gorm:"not null;uniqueIndex"`
	ExpiresAt   time.Time `gorm:"not null"`
}

func (TeamInvite) TableName() string {
	return "team_invite"
}

func (i *TeamInvite) IsExpired() bool {
	return !time.Now().Before(i.ExpiresAt)
}
