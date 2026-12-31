package teamrules

import (
	"context"
	"slices"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

// ErrTCPAdminsOnly applies to self-hosted servers too, unlike everything else
// in this package.
var ErrTCPAdminsOnly = &Refusal{"tcp_admins_only", "Only owners and admins can open TCP tunnels in this team. An owner or admin can change this in the team's settings"}

// Member is what decides which tunnels a person may open in their team.
type Member struct {
	ID          uint
	SecretKey   string
	TeamID      uint
	Role        string
	TCPAccess   string
	IsSuperuser bool
}

// LoadMembers returns the listed members by team user id. Those who have left
// their team are missing from the result.
func LoadMembers(ctx context.Context, db *gorm.DB, teamUserIDs []uint) (map[uint]Member, error) {
	members := make(map[uint]Member, len(teamUserIDs))
	for ids := range slices.Chunk(teamUserIDs, 500) {
		var rows []Member
		if err := db.WithContext(ctx).Table("team_users AS m").
			Select("m.id, m.secret_key, m.team_id, m.role, t.tcp_access, COALESCE(u.is_superuser, FALSE) AS is_superuser").
			Joins(`LEFT JOIN "team" AS t ON t.id = m.team_id`).
			Joins(`LEFT JOIN "user" AS u ON u.id = m.user_id`).
			Where("m.id IN ?", ids).Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			members[row.ID] = row
		}
	}
	return members, nil
}

// RefuseTCP returns why the member may not open TCP tunnels, or nil.
func (m Member) RefuseTCP() error {
	member := models.TeamUser{Role: m.Role, User: models.User{IsSuperuser: m.IsSuperuser}}
	if m.TCPAccess == models.TCPAccessAdmins && !member.CanManageTeam() {
		return ErrTCPAdminsOnly
	}
	return nil
}

// CheckTCP returns a *Refusal if the member may not open TCP tunnels, and any
// other error if that could not be found out.
func CheckTCP(ctx context.Context, db *gorm.DB, teamUserID uint) error {
	members, err := LoadMembers(ctx, db, []uint{teamUserID})
	if err != nil {
		return err
	}
	member, ok := members[teamUserID]
	if !ok {
		return ErrNoTeam
	}
	return member.RefuseTCP()
}
