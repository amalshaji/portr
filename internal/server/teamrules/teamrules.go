// Package teamrules decides whether a team on a hosted server may run tunnels.
// The dashboard asks when a tunnel is requested. The tunnel server asks when it
// connects, and again every few seconds while it is open.
package teamrules

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/support"
	"gorm.io/gorm"
)

// Refusal is an answer that a person can act on, as opposed to a failure to
// find out.
type Refusal struct {
	Code    string
	Message string
}

func (r *Refusal) Error() string { return r.Message }

// Is compares codes, because a message can name the server's support address.
func (r *Refusal) Is(target error) bool {
	other, ok := target.(*Refusal)
	return ok && other.Code == r.Code
}

// Suspended is ErrSuspended with the way to reach support.
func Suspended() *Refusal {
	return &Refusal{ErrSuspended.Code, "This team is suspended. " + support.Contact() + " to find out why"}
}

var (
	ErrSuspended = &Refusal{"team_suspended", "This team is suspended"}
	ErrNoTeam    = &Refusal{"team_missing", "This team no longer exists"}
	ErrNoPlan    = &Refusal{"no_plan", "This team has no active plan. Its owner can choose one in the dashboard"}
)

// LateRenewal is how long tunnels stay open after the paid time ends, while
// Razorpay is still collecting the next payment.
const LateRenewal = 7 * 24 * time.Hour

// Rules is what applies to one team right now.
type Rules struct {
	Suspended bool
	// Plan is the plan in force, or empty. A team can have one that it pays for
	// and one from staff. The bigger one counts.
	Plan string
	// PlanGiven is true when that plan is from staff.
	PlanGiven bool
	// PlanUntil is when its paid or given time ends. Nil means no end.
	PlanUntil *time.Time
	// Limits is what the plan allows. A team without a plan can already invite
	// people and add a domain, up to the most that any plan allows.
	Limits models.Plan
	// Data is what the team's tunnels carried in its current period. It is nil
	// without a plan.
	Data *Data
}

// offer takes the plan if it is better than the one in force.
func (r *Rules) offer(plan string, given bool, until *time.Time) {
	if r.Plan != "" {
		if r.Plan == models.PlanTeam && plan != models.PlanTeam {
			return
		}
		sameSize := r.Plan == plan
		lastsLonger := r.PlanUntil != nil && (until == nil || until.After(*r.PlanUntil))
		if sameSize && !lastsLonger {
			return
		}
	}
	r.Plan, r.PlanGiven, r.PlanUntil = plan, given, until
}

// RefuseTunnels returns why the team may not run tunnels, or nil.
func (r Rules) RefuseTunnels() error {
	if r.Suspended {
		return Suspended()
	}
	if r.Plan == "" {
		return ErrNoPlan
	}
	if r.Data != nil && r.Data.Used >= r.Data.Limit {
		return r.dataUsedUp()
	}
	return nil
}

// Load returns the rules of the listed teams. Teams that do not exist are
// missing from the result.
func Load(ctx context.Context, db *gorm.DB, teamIDs []uint) (map[uint]Rules, error) {
	db = db.WithContext(ctx)
	now := time.Now().UTC()
	var plans []models.Plan
	if err := db.Find(&plans).Error; err != nil {
		return nil, err
	}
	rules := make(map[uint]Rules, len(teamIDs))
	for ids := range slices.Chunk(teamIDs, 500) {
		var teams []models.Team
		if err := db.Select("id", "suspended_at", "given_plan", "given_plan_until").Where("id IN ?", ids).Find(&teams).Error; err != nil {
			return nil, err
		}
		var subscriptions []models.Subscription
		if err := db.Where("team_id IN ? AND paid_until > ?", ids, now.Add(-LateRenewal)).Find(&subscriptions).Error; err != nil {
			return nil, err
		}
		for _, team := range teams {
			rule := Rules{Suspended: team.SuspendedAt != nil}
			if team.GivenPlan != "" && (team.GivenPlanUntil == nil || team.GivenPlanUntil.After(now)) {
				rule.offer(team.GivenPlan, true, team.GivenPlanUntil)
			}
			rules[team.ID] = rule
		}
		for _, subscription := range subscriptions {
			rule, ok := rules[subscription.TeamID]
			if !ok || (!subscription.PaidUntil.After(now) && !willRenew(subscription.Status)) {
				continue
			}
			rule.offer(subscription.Plan, false, subscription.PaidUntil)
			rules[subscription.TeamID] = rule
		}
	}
	for id, rule := range rules {
		if rule.Limits = limitsOf(plans, rule.Plan); rule.Plan != "" && rule.Limits.ID == "" {
			return nil, fmt.Errorf("plan %q is missing from the plan table", rule.Plan)
		}
		rules[id] = rule
	}
	if err := loadData(db, rules, now); err != nil {
		return nil, err
	}
	return rules, nil
}

// LoadOne returns the rules of one team, or ErrNoTeam.
func LoadOne(ctx context.Context, db *gorm.DB, teamID uint) (Rules, error) {
	rules, err := Load(ctx, db, []uint{teamID})
	if err != nil {
		return Rules{}, err
	}
	team, ok := rules[teamID]
	if !ok {
		return Rules{}, ErrNoTeam
	}
	return team, nil
}

// willRenew reports whether another payment may still come. Authenticated means
// that the first one is due at a later time. Halted means that Razorpay's own
// retries failed, but the customer can still pay.
func willRenew(status string) bool {
	switch status {
	case "authenticated", "active", "pending", "halted":
		return true
	default:
		return false
	}
}

// CheckTunnels returns a *Refusal if the team may not run tunnels, and any
// other error if that could not be found out.
func CheckTunnels(ctx context.Context, db *gorm.DB, teamID uint) error {
	team, err := LoadOne(ctx, db, teamID)
	if err != nil {
		return err
	}
	return team.RefuseTunnels()
}

// Refused is CheckTunnels for rules that are already loaded.
func Refused(rules map[uint]Rules, teamID uint) error {
	team, ok := rules[teamID]
	if !ok {
		return ErrNoTeam
	}
	return team.RefuseTunnels()
}
