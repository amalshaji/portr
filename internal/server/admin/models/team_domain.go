package models

import (
	"regexp"
	"slices"
	"time"
)

// domainTrust is how long a domain keeps counting when DNS gives no answer.
const domainTrust = 7 * 24 * time.Hour

// TeamDomain is an email domain whose people may join the team without an
// invite, while a DNS record with Token shows that the team controls it.
type TeamDomain struct {
	Model
	Timestamps
	TeamID uint   `gorm:"not null;uniqueIndex:idx_team_domain_team_domain,priority:1"`
	Team   Team   `gorm:"constraint:OnDelete:CASCADE"`
	Domain string `gorm:"not null;index;uniqueIndex:idx_team_domain_team_domain,priority:2"`
	Token  string `gorm:"not null"`
	// FoundAt is when the record was last seen. It is nil when it is missing.
	FoundAt   *time.Time
	CheckedAt *time.Time
}

func (TeamDomain) TableName() string {
	return "team_domain"
}

// DomainTrustedSince is the oldest FoundAt that still counts.
func DomainTrustedSince() time.Time {
	return time.Now().UTC().Add(-domainTrust)
}

func (d *TeamDomain) IsVerified() bool {
	return d.FoundAt != nil && d.FoundAt.After(DomainTrustedSince())
}

// Record is the text of the DNS record that the team adds to the domain.
func (d *TeamDomain) Record() string {
	return "portr-verify=" + d.Token
}

// TeamRemoval keeps someone the team removed from joining again by themselves.
type TeamRemoval struct {
	Model
	CreatedAt time.Time
	TeamID    uint `gorm:"not null;uniqueIndex:idx_team_removal_team_user,priority:1"`
	UserID    uint `gorm:"not null;uniqueIndex:idx_team_removal_team_user,priority:2"`
	// Email is the address the person had, in case it comes back on another
	// account.
	Email string `gorm:"not null;default:''"`
}

func (TeamRemoval) TableName() string {
	return "team_removal"
}

var hostname = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

// IsHostname reports whether a normalized domain can have DNS records.
func IsHostname(domain string) bool {
	return len(domain) <= 253 && hostname.MatchString(domain)
}

// Anyone can get an address at these domains.
var publicEmailDomains = []string{
	"aol.com", "duck.com", "fastmail.com", "gmail.com", "gmx.com", "gmx.net", "googlemail.com",
	"hey.com", "hotmail.com", "icloud.com", "live.com", "mac.com", "mail.com", "me.com", "msn.com",
	"outlook.com", "pm.me", "proton.me", "protonmail.com", "qq.com", "rediffmail.com",
	"tutanota.com", "yahoo.co.in", "yahoo.com", "yahoo.in", "yandex.com", "ymail.com", "zoho.com",
	"zohomail.in",
}

func IsPublicEmailDomain(domain string) bool {
	return slices.Contains(publicEmailDomains, domain)
}
