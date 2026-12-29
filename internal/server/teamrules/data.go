package teamrules

import (
	"fmt"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/support"
	"github.com/amalshaji/portr/internal/server/usage"
	"gorm.io/gorm"
)

const gigabyte = 1_000_000_000

// Data is how much of its plan's data a team has used. Both numbers are bytes.
type Data struct {
	Used  int64 `json:"used"`
	Limit int64 `json:"limit"`
	// Start and End are the period. It counts whole days, so the day on which a
	// new period starts belongs to that period.
	Start time.Time `json:"period_start"`
	End   time.Time `json:"period_end"`
}

// StartDay is the first day that counts.
func (d *Data) StartDay() string {
	return d.Start.Format(time.DateOnly)
}

// loadData adds up what teams with a plan used since their period started.
func loadData(db *gorm.DB, rules map[uint]Rules, now time.Time) error {
	conditions := make([]string, 0, len(rules))
	values := make([]any, 0, 2*len(rules))
	for id, rule := range rules {
		if rule.Plan == "" {
			continue
		}
		anchor := time.Date(2026, 1, 1, 0, 0, 0, 0, usage.Zone(true))
		if !rule.PlanGiven && rule.PlanUntil != nil {
			anchor = *rule.PlanUntil
		}
		start, end := period(anchor.In(usage.Zone(true)), now)
		rule.Data = &Data{Limit: int64(rule.Limits.MaxDataGB) * gigabyte, Start: start, End: end}
		rules[id] = rule
		conditions = append(conditions, "(team_id = ? AND day >= ?)")
		values = append(values, id, rule.Data.StartDay())
	}
	// Every team brings two values, and databases limit how many a query has.
	for len(conditions) > 0 {
		n := min(len(conditions), 500)
		var used []struct {
			TeamID uint
			Bytes  int64
		}
		if err := db.Model(&models.UsageTeamDaily{}).Select("team_id, CAST(SUM(bytes) AS BIGINT) AS bytes").
			Where(strings.Join(conditions[:n], " OR "), values[:2*n]...).Group("team_id").Find(&used).Error; err != nil {
			return err
		}
		for _, team := range used {
			rules[team.TeamID].Data.Used = team.Bytes
		}
		conditions, values = conditions[n:], values[2*n:]
	}
	return nil
}

// period returns the month around now that starts on the day of the month of
// anchor. It works for an anchor before and after now, because the end of the
// paid time is also the start of the next period.
func period(anchor, now time.Time) (start, end time.Time) {
	months := (now.Year()-anchor.Year())*12 + int(now.Month()) - int(anchor.Month()) + 1
	for addMonths(anchor, months).After(now) {
		months--
	}
	return addMonths(anchor, months), addMonths(anchor, months+1)
}

// addMonths stays in the month that it lands in. The month after 31 January
// ends on 28 February, not on 3 March.
func addMonths(at time.Time, months int) time.Time {
	year, month, day := at.Date()
	last := time.Date(year, month+time.Month(months)+1, 0, 0, 0, 0, 0, at.Location()).Day()
	return time.Date(year, month+time.Month(months), min(day, last), at.Hour(), at.Minute(), at.Second(), 0, at.Location())
}

func (r Rules) dataUsedUp() *Refusal {
	more := support.Contact() + " if your team needs more"
	if r.Plan == models.PlanSolo {
		more = "The team's owner can move to the Team plan in the dashboard"
	}
	return &Refusal{"data_limit", fmt.Sprintf("This team has used the %d GB of data in its %s plan. The next period starts on %s. %s",
		r.Limits.MaxDataGB, r.Limits.Name, r.Data.End.Format("2 January"), more)}
}
