package models

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
)

type Team struct {
	Model
	Timestamps
	Name      string     `gorm:"not null" json:"name"`
	Slug      string     `gorm:"uniqueIndex;not null" json:"slug"`
	Users     []User     `gorm:"many2many:team_users;" json:"users,omitempty"`
	TeamUsers []TeamUser `json:"team_users,omitempty"`
	// ClientTemplate is the team-managed tunnels/groups fragment served to the
	// cli. Served only by the config template endpoint, never in team payloads.
	ClientTemplate string `gorm:"type:text;not null;default:''" json:"-"`
	// AutoSignup lets people on the team's verified domains join. It is only
	// used on hosted servers.
	AutoSignup bool `gorm:"not null;default:false" json:"-"`
	// DeletedAt hides a deleted team from every query on this model. Its row
	// stays for a while, so that nobody else gets its addresses.
	DeletedAt gorm.DeletedAt `json:"-"`
	// SuspendedAt is set while the team may not run tunnels. It is only used on
	// hosted servers.
	SuspendedAt *time.Time `json:"-"`
	// GivenPlan is a plan that staff gave a hosted team without a payment, or
	// empty. It ends at GivenPlanUntil, if that is set.
	GivenPlan      string     `gorm:"not null;default:''" json:"-"`
	GivenPlanUntil *time.Time `json:"-"`
	// SuspendedReason is a note for staff. The team never sees it.
	SuspendedReason string `gorm:"type:text;not null;default:''" json:"-"`
	// ReservedSubdomainLimit replaces the hosted server's limit for this team.
	ReservedSubdomainLimit *int `json:"-"`
	// DataWarnedFor and DataPausedFor are the period and plan that the owner
	// was last emailed about, at 80% of the plan's data and when it was used up.
	DataWarnedFor string `gorm:"not null;default:''" json:"-"`
	DataPausedFor string `gorm:"not null;default:''" json:"-"`
	// TCPAccess is who can open TCP tunnels.
	TCPAccess string `gorm:"not null;default:'everyone'" json:"-"`
	// TunnelAccess is who can open the team's HTTP tunnels.
	TunnelAccess string `gorm:"not null;default:'public'" json:"-"`
}

const (
	TCPAccessEveryone = "everyone"
	TCPAccessAdmins   = "admins"
)

func (Team) TableName() string {
	return "team"
}

func (t *Team) BeforeCreate(tx *gorm.DB) error {
	if t.Slug == "" {
		t.Slug = MakeSlug(t.Name)
	}
	return nil
}

// MakeSlug turns a team name into the form used in web addresses. It is empty
// when the name has no latin letters or digits.
func MakeSlug(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, " ", "-")

	reg := regexp.MustCompile(`[^a-z0-9-]+`)
	s = reg.ReplaceAllString(s, "")

	reg = regexp.MustCompile(`-+`)
	s = reg.ReplaceAllString(s, "-")

	s = strings.Trim(s, "-")

	return s
}

type TeamUser struct {
	Model
	Timestamps
	SecretKey string `gorm:"uniqueIndex;not null" json:"secret_key"`
	Role      string `gorm:"default:'member'" json:"role"`
	TeamID    uint   `gorm:"uniqueIndex:idx_team_users_team_user_unique" json:"team_id"`
	Team      Team   `json:"team,omitempty"`
	UserID    uint   `gorm:"uniqueIndex:idx_team_users_team_user_unique" json:"user_id"`
	User      User   `json:"user,omitempty"`
}

func (TeamUser) TableName() string {
	return "team_users"
}

// DeletedTeamMember is who was in a deleted team, in case it is restored.
type DeletedTeamMember struct {
	Model
	TeamID uint   `gorm:"not null;uniqueIndex:idx_deleted_team_member_team_user,priority:1"`
	UserID uint   `gorm:"not null;uniqueIndex:idx_deleted_team_member_team_user,priority:2"`
	Role   string `gorm:"not null"`
}

func (DeletedTeamMember) TableName() string {
	return "deleted_team_member"
}

const (
	DefaultTeamSlug = "default-team"
	RoleOwner       = "owner"
	RoleAdmin       = "admin"
	RoleMember      = "member"
)

// IsValidTeamRole reports whether a role can be given to an invited person.
// Owner is not one of them: it comes with creating the team.
func IsValidTeamRole(role string) bool {
	return role == RoleAdmin || role == RoleMember
}

func (tu *TeamUser) BeforeCreate(tx *gorm.DB) error {
	if tu.SecretKey == "" {
		tu.SecretKey = GenerateSecretKey()
	}
	return nil
}

func GenerateSecretKey() string {
	bytes := make([]byte, 21)
	if _, err := rand.Read(bytes); err != nil {
		panic(err)
	}
	return "portr_" + hex.EncodeToString(bytes)
}

func (tu *TeamUser) IsOwner() bool {
	return tu.Role == RoleOwner
}

// IsAdmin reports whether the member can manage people and team settings.
// Owners can do everything admins can.
func (tu *TeamUser) IsAdmin() bool {
	return tu.Role == RoleAdmin || tu.IsOwner()
}

func (tu *TeamUser) CanManageTeam() bool {
	return tu.IsAdmin() || tu.User.IsSuperuser
}

// CanManageMember reports whether tu may remove or change target. Only owners
// can act on other owners.
func (tu *TeamUser) CanManageMember(target *TeamUser) bool {
	if target.IsOwner() && !tu.IsOwner() && !tu.User.IsSuperuser {
		return false
	}
	return tu.CanManageTeam()
}
