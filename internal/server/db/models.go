package db

import (
	"time"

	"github.com/amalshaji/portr/internal/server/teamrules"
)

type Connection struct {
	ID        string `gorm:"primarykey"`
	Type      string
	Subdomain *string
	Port      *uint32
	Status    string
	CreatedAt time.Time
	StartedAt *time.Time
	ClosedAt  *time.Time
	// Reconnecting is set when a client that lost its tunnel asks to continue
	// on this connection, until it is back.
	Reconnecting bool `gorm:"not null;default:false"`
	CreatedByID  uint
	CreatedBy    TeamUser
	// Team is what applies to the owner's team. It is only filled in on hosted
	// servers.
	Team teamrules.Rules `gorm:"-"`
}

func (Connection) TableName() string {
	return "connection"
}

type TeamUser struct {
	ID        uint `gorm:"primarykey"`
	CreatedAt time.Time
	UpdatedAt time.Time
	SecretKey string
	Role      string
	TeamID    uint32
	UserID    uint32
}

func (TeamUser) TableName() string {
	return "team_users"
}
