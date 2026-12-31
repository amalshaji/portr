package usage

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/gorm"
)

var (
	ErrRange = errors.New("unknown range")
	ErrGroup = errors.New("unknown group")
)

// maxRows is how many addresses or people a report lists.
const maxRows = 100

// Query says which numbers of a team to report.
type Query struct {
	TeamID uint
	Range  string // 24h, 7d or 30d
	Group  string // time, address or person
	// Address limits the report to one address, if it is set.
	Address *string
}

// Numbers are the counts with the typical response time.
type Numbers struct {
	models.UsageCounts
	// TypicalMs is about the median time to the first byte of an answer, or nil
	// without any.
	TypicalMs *int64 `json:"typical_ms"`
}

// Row is one hour, day, address or person.
type Row struct {
	// Start is when an hour or day starts.
	Start *time.Time `json:"start,omitempty"`
	// Address is empty for TCP tunnels.
	Address *string `json:"address,omitempty"`
	Person  *Person `json:"person,omitempty"`
	Numbers
}

type Person struct {
	ID uint `json:"id"`
	// Email is empty once the account is gone.
	Email string `json:"email"`
}

type Report struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Total is for From to To, and Before for as many hours or days before
	// From. The last hour or day of Total is not over yet.
	Total  Numbers `json:"total"`
	Before Numbers `json:"before"`
	Rows   []Row   `json:"rows"`
	// RowCount is more than the length of Rows if some were left out.
	RowCount int `json:"row_count"`
}

// table is where a range is read from.
type table struct {
	name   string
	column string
	starts []time.Time // of each hour or day, from the oldest on
	value  func(time.Time) any
}

func (t table) at(back int) any {
	return t.value(t.starts[len(t.starts)-1-back])
}

func tableFor(name string, now time.Time, zone *time.Location) (table, error) {
	periods := map[string]int{"24h": 24, "7d": 7, "30d": 30}[name]
	if periods == 0 {
		return table{}, ErrRange
	}
	// Twice as many, for the comparison.
	starts := make([]time.Time, 2*periods)
	if name == "24h" {
		hour := now.UTC().Truncate(time.Hour)
		for i := range starts {
			starts[len(starts)-1-i] = hour.Add(-time.Duration(i) * time.Hour)
		}
		return table{"usage_hourly", "hour", starts, func(at time.Time) any { return at }}, nil
	}
	year, month, day := now.In(zone).Date()
	for i := range starts {
		starts[len(starts)-1-i] = time.Date(year, month, day-i, 0, 0, 0, 0, zone)
	}
	return table{"usage_daily", "day", starts, func(at time.Time) any { return at.Format(time.DateOnly) }}, nil
}

// Read reports a team's numbers. Days are in the zone that they were counted in.
func Read(ctx context.Context, db *gorm.DB, zone *time.Location, query Query) (*Report, error) {
	return read(ctx, db, time.Now(), zone, query)
}

func read(ctx context.Context, db *gorm.DB, now time.Time, zone *time.Location, query Query) (*Report, error) {
	from, err := tableFor(query.Range, now, zone)
	if err != nil {
		return nil, err
	}
	periods := len(from.starts) / 2
	sums := make([]string, len(models.UsageColumns))
	for i, column := range models.UsageColumns {
		sums[i] = "CAST(COALESCE(SUM(" + column + "), 0) AS BIGINT) AS " + column
	}
	counted := func() *gorm.DB {
		rows := db.WithContext(ctx).Table(from.name).Where("team_id = ?", query.TeamID)
		if query.Address != nil {
			rows = rows.Where("address = ?", *query.Address)
		}
		return rows
	}
	total := strings.Join(sums, ", ")
	current := func() *gorm.DB { return counted().Where(from.column+" >= ?", from.at(periods-1)) }

	report := &Report{From: from.starts[periods], To: now.In(from.starts[0].Location())}
	if err := current().Select(total).Take(&report.Total.UsageCounts).Error; err != nil {
		return nil, err
	}
	if err := counted().Where(from.column+" >= ? AND "+from.column+" < ?", from.at(2*periods-1), from.at(periods-1)).
		Select(total).Take(&report.Before.UsageCounts).Error; err != nil {
		return nil, err
	}

	switch query.Group {
	case "time":
		err = report.byTime(current().Select(from.column+", "+total).Group(from.column), from, periods)
	case "address":
		err = report.byAddress(current().Select("address, " + total).Group("address"))
	case "person":
		err = report.byPerson(current().Select("user_id, "+total).Group("user_id"), db.WithContext(ctx))
	default:
		err = ErrGroup
	}
	if err != nil {
		return nil, err
	}
	report.Total.TypicalMs = typical(&report.Total.UsageCounts)
	report.Before.TypicalMs = typical(&report.Before.UsageCounts)
	for i := range report.Rows {
		report.Rows[i].TypicalMs = typical(&report.Rows[i].UsageCounts)
	}
	return report, nil
}

// byTime lists every hour or day, also those without traffic.
func (r *Report) byTime(query *gorm.DB, from table, periods int) error {
	counts := make(map[any]models.UsageCounts)
	if from.column == "hour" {
		var hours []models.UsageHourly
		if err := query.Find(&hours).Error; err != nil {
			return err
		}
		for _, hour := range hours {
			counts[hour.Hour.UTC()] = hour.UsageCounts
		}
	} else {
		var days []models.UsageDaily
		if err := query.Find(&days).Error; err != nil {
			return err
		}
		for _, day := range days {
			counts[day.Day] = day.UsageCounts
		}
	}
	for _, start := range from.starts[periods:] {
		r.Rows = append(r.Rows, Row{Start: &start, Numbers: Numbers{UsageCounts: counts[from.value(start)]}})
	}
	r.RowCount = len(r.Rows)
	return nil
}

func (r *Report) byAddress(query *gorm.DB) error {
	var addresses []models.UsageDaily
	if err := query.Find(&addresses).Error; err != nil {
		return err
	}
	rows := make([]Row, 0, len(addresses))
	for _, address := range addresses {
		rows = append(rows, Row{Address: &address.Address, Numbers: Numbers{UsageCounts: address.UsageCounts}})
	}
	r.busiest(rows)
	return nil
}

func (r *Report) byPerson(query, db *gorm.DB) error {
	var people []models.UsageDaily
	if err := query.Find(&people).Error; err != nil {
		return err
	}
	rows := make([]Row, 0, len(people))
	for _, person := range people {
		rows = append(rows, Row{Person: &Person{ID: person.UserID}, Numbers: Numbers{UsageCounts: person.UsageCounts}})
	}
	r.busiest(rows)

	ids := make([]uint, 0, len(r.Rows))
	for _, row := range r.Rows {
		ids = append(ids, row.Person.ID)
	}
	var users []models.User
	if err := db.Select("id", "email").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return err
	}
	for _, user := range users {
		for _, row := range r.Rows {
			if row.Person.ID == user.ID {
				row.Person.Email = user.Email
			}
		}
	}
	return nil
}

func (r *Report) busiest(rows []Row) {
	slices.SortStableFunc(rows, func(a, b Row) int {
		return cmp.Or(cmp.Compare(b.Requests, a.Requests), cmp.Compare(b.Bytes, a.Bytes))
	})
	r.RowCount = len(rows)
	r.Rows = rows[:min(len(rows), maxRows)]
}

// typical estimates the median from the counts in each time range.
func typical(counts *models.UsageCounts) *int64 {
	ranges := timeCounts(counts)
	var all int64
	for _, count := range ranges {
		all += count
	}
	if all == 0 {
		return nil
	}
	var seen int64
	var lower time.Duration
	for i, limit := range timeLimits {
		if 2*(seen+ranges[i]) >= all {
			// As if the times were spread evenly over the range.
			share := (float64(all)/2 - float64(seen)) / float64(ranges[i])
			ms := (lower + time.Duration(share*float64(limit-lower))).Milliseconds()
			return &ms
		}
		seen += ranges[i]
		lower = limit
	}
	slowest := lower.Milliseconds()
	return &slowest
}
