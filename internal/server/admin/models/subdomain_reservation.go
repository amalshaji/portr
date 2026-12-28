package models

import "time"

// SubdomainReservation holds a name for a team. TeamUserID is the member who
// made it, or nil once they have left.
type SubdomainReservation struct {
	ID         uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Subdomain  string    `gorm:"not null" json:"subdomain"`
	TeamID     uint      `gorm:"not null;index" json:"team_id"`
	TeamUserID *uint     `gorm:"index" json:"team_user_id"`
	TeamUser   *TeamUser `json:"-"`
	CreatedAt  time.Time `json:"created_at"`
}

func (SubdomainReservation) TableName() string {
	return "subdomain_reservation"
}
