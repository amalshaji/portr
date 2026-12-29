// Package teamrules decides whether a team on a hosted server may run tunnels.
// The dashboard asks when a tunnel is requested. The tunnel server asks when it
// connects, and again every few seconds while it is open.
package teamrules

import (
	"context"
	"slices"
	"time"

	"gorm.io/gorm"
)

// Refusal is an answer that a person can act on, as opposed to a failure to
// find out.
type Refusal struct {
	Code    string
	Message string
}

func (r *Refusal) Error() string { return r.Message }

var (
	ErrSuspended = &Refusal{"team_suspended", "This team is suspended. Contact support to find out why"}
	ErrNoTeam    = &Refusal{"team_missing", "This team no longer exists"}
)

// Rules is what applies to one team right now.
type Rules struct {
	Suspended bool
}

// RefuseTunnels returns why the team may not run tunnels, or nil.
func (r Rules) RefuseTunnels() error {
	if r.Suspended {
		return ErrSuspended
	}
	return nil
}

type teamRow struct {
	ID          uint
	SuspendedAt *time.Time
}

// Load returns the rules of the listed teams. Teams that do not exist are
// missing from the result.
func Load(ctx context.Context, db *gorm.DB, teamIDs []uint) (map[uint]Rules, error) {
	rules := make(map[uint]Rules, len(teamIDs))
	for ids := range slices.Chunk(teamIDs, 500) {
		var teams []teamRow
		if err := db.WithContext(ctx).Table("team").Select("id", "suspended_at").Where("id IN ?", ids).Find(&teams).Error; err != nil {
			return nil, err
		}
		for _, team := range teams {
			rules[team.ID] = Rules{Suspended: team.SuspendedAt != nil}
		}
	}
	return rules, nil
}

// CheckTunnels returns a *Refusal if the team may not run tunnels, and any
// other error if that could not be found out.
func CheckTunnels(ctx context.Context, db *gorm.DB, teamID uint) error {
	rules, err := Load(ctx, db, []uint{teamID})
	if err != nil {
		return err
	}
	return Refused(rules, teamID)
}

// Refused is CheckTunnels for rules that are already loaded.
func Refused(rules map[uint]Rules, teamID uint) error {
	team, ok := rules[teamID]
	if !ok {
		return ErrNoTeam
	}
	return team.RefuseTunnels()
}
