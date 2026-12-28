package models

import "time"

// CustomDomain is a customer's own address for one of their team's reserved
// subdomains. The team shows that it controls the address with a CNAME record
// to a target made for this row.
type CustomDomain struct {
	Model
	Timestamps
	TeamID uint   `gorm:"not null;uniqueIndex:idx_custom_domain_team_domain,priority:1"`
	Team   Team   `gorm:"constraint:OnDelete:CASCADE"`
	Domain string `gorm:"not null;uniqueIndex:idx_custom_domain_team_domain,priority:2;uniqueIndex:idx_custom_domain_verified,where:verified_at IS NOT NULL"`
	// The reservation is gone once the subdomain is released.
	ReservationID *uint
	Reservation   *SubdomainReservation `gorm:"constraint:OnDelete:SET NULL"`
	Token         string                `gorm:"uniqueIndex;not null"`
	// VerifiedAt is set while the team has the address. Only one team can.
	VerifiedAt *time.Time
	// FailingSince is when a check first found the record missing.
	FailingSince *time.Time
	CheckedAt    *time.Time
}

func (CustomDomain) TableName() string {
	return "custom_domain"
}

const (
	CustomDomainWaiting = "waiting"
	CustomDomainActive  = "active"
	CustomDomainFailing = "failing"
)

// Status describes the DNS record. Failing domains still work.
func (d *CustomDomain) Status() string {
	switch {
	case d.VerifiedAt == nil:
		return CustomDomainWaiting
	case d.FailingSince != nil:
		return CustomDomainFailing
	default:
		return CustomDomainActive
	}
}
