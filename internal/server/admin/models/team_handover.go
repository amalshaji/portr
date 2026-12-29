package models

import "time"

// TeamHandover is an owner's open request that another member becomes the
// owner. Accepting or cancelling deletes it.
type TeamHandover struct {
	Model
	Timestamps
	TeamID     uint      `gorm:"not null;uniqueIndex"`
	TeamUserID uint      `gorm:"not null"`
	TeamUser   TeamUser  `json:"-"`
	ExpiresAt  time.Time `gorm:"not null"`
}

func (TeamHandover) TableName() string {
	return "team_handover"
}
