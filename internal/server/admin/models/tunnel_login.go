package models

import "time"

const (
	// TunnelAccessPublic lets anyone with the link open the team's HTTP tunnels.
	TunnelAccessPublic = "public"
	// TunnelAccessTeam asks visitors to sign in as a member of the team.
	TunnelAccessTeam = "team"
)

// TunnelLoginPath is the dashboard's step for visitors of team-only tunnels.
const TunnelLoginPath = "/tunnel-login"

// TunnelLoginCode lets one browser, the one that holds the secret behind
// Challenge, show one tunnel address who it belongs to.
type TunnelLoginCode struct {
	Model
	CodeHash  string    `gorm:"uniqueIndex;not null"`
	Challenge string    `gorm:"not null"`
	Host      string    `gorm:"not null"`
	TeamID    uint      `gorm:"not null"`
	UserID    uint      `gorm:"not null"`
	User      User      `gorm:"constraint:OnDelete:CASCADE"`
	ExpiresAt time.Time `gorm:"index;not null"`
}

func (TunnelLoginCode) TableName() string {
	return "tunnel_login_code"
}

// ServerKey is a secret that the server made for itself.
type ServerKey struct {
	Name  string `gorm:"primaryKey"`
	Value string `gorm:"not null"`
}

func (ServerKey) TableName() string {
	return "server_key"
}
