package usage

import (
	"context"
	"sync"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/charmbracelet/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// saveInterval is the most traffic that a crash can lose.
const saveInterval = 30 * time.Second

const saveTimeout = 20 * time.Second

// india is the time zone of hosted servers' days. It has no daylight saving.
var india = time.FixedZone("IST", 5*3600+30*60)

// Counter adds up traffic in memory and saves it every 30 seconds. A nil
// Counter counts nothing.
type Counter struct {
	db   *gorm.DB
	zone *time.Location

	mu     sync.Mutex
	meters map[Key]*Meter
	// saving lets one save run at a time.
	saving sync.Mutex
}

func NewCounter(db *gorm.DB, hosted bool) *Counter {
	return &Counter{db: db, zone: Zone(hosted), meters: make(map[Key]*Meter)}
}

// Zone is the time zone that days are counted in.
func Zone(hosted bool) *time.Location {
	if hosted {
		return india
	}
	return time.UTC
}

// Open returns the meter for a tunnel. The caller calls release when nothing
// more can pass through the tunnel.
func (c *Counter) Open(key Key) (meter *Meter, release func()) {
	if c == nil {
		return nil, func() {}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	meter = c.meters[key]
	if meter == nil {
		meter = &Meter{}
		c.meters[key] = meter
	}
	meter.tunnels++
	return meter, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		meter.tunnels--
	}
}

// Run saves the counts until ctx ends. Call Save once more after the tunnels
// have closed.
func (c *Counter) Run(ctx context.Context) {
	ticker := time.NewTicker(saveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.Save(ctx)
		}
	}
}

// Save adds the counts since the last save to the database. If that fails they
// stay in memory for the next save.
func (c *Counter) Save(ctx context.Context) {
	c.saving.Lock()
	defer c.saving.Unlock()

	now := time.Now()
	hour, day := now.UTC().Truncate(time.Hour), now.In(c.zone).Format(time.DateOnly)
	counts := c.take()
	if len(counts) == 0 {
		return
	}
	daily := make([]models.UsageDaily, 0, len(counts))
	hourly := make([]models.UsageHourly, 0, len(counts))
	bytes := make(map[uint]int64)
	for key, count := range counts {
		bytes[key.TeamID] += count.Bytes
		daily = append(daily, models.UsageDaily{TeamID: key.TeamID, Day: day, Address: key.Address, UserID: key.UserID, UsageCounts: count})
		hourly = append(hourly, models.UsageHourly{TeamID: key.TeamID, Hour: hour, Address: key.Address, UserID: key.UserID, UsageCounts: count})
	}

	teams := make([]models.UsageTeamDaily, 0, len(bytes))
	for teamID, count := range bytes {
		teams = append(teams, models.UsageTeamDaily{TeamID: teamID, Day: day, Bytes: count})
	}

	ctx, cancel := context.WithTimeout(ctx, saveTimeout)
	defer cancel()
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "team_id"}, {Name: "day"}},
			DoUpdates: clause.Assignments(map[string]any{"bytes": gorm.Expr("usage_team_daily.bytes + excluded.bytes")}),
		}).CreateInBatches(teams, 200).Error; err != nil {
			return err
		}
		if err := tx.Clauses(addTo("usage_daily", "day")).CreateInBatches(daily, 200).Error; err != nil {
			return err
		}
		return tx.Clauses(addTo("usage_hourly", "hour")).CreateInBatches(hourly, 200).Error
	})
	if err != nil {
		log.Error("Failed to save traffic counts, trying again later", "error", err)
		c.putBack(counts)
	}
}

// addTo adds new counts to the row that is already there.
func addTo(table, period string) clause.OnConflict {
	sums := make(map[string]any, len(models.UsageColumns))
	for _, column := range models.UsageColumns {
		sums[column] = gorm.Expr(table + "." + column + " + excluded." + column)
	}
	return clause.OnConflict{
		Columns:   []clause.Column{{Name: "team_id"}, {Name: period}, {Name: "address"}, {Name: "user_id"}},
		DoUpdates: clause.Assignments(sums),
	}
}

// take empties the meters and forgets those without a tunnel.
func (c *Counter) take() map[Key]models.UsageCounts {
	c.mu.Lock()
	defer c.mu.Unlock()
	counts := make(map[Key]models.UsageCounts)
	for key, meter := range c.meters {
		if count := meter.take(); count != (models.UsageCounts{}) {
			counts[key] = count
		}
		if meter.tunnels == 0 {
			delete(c.meters, key)
		}
	}
	return counts
}

func (c *Counter) putBack(counts map[Key]models.UsageCounts) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, count := range counts {
		meter := c.meters[key]
		if meter == nil {
			meter = &Meter{}
			c.meters[key] = meter
		}
		meter.add(count)
	}
}

func (m *Meter) take() models.UsageCounts {
	return models.UsageCounts{
		Requests:  m.requests.Swap(0),
		Status2xx: m.status[0].Swap(0),
		Status3xx: m.status[1].Swap(0),
		Status4xx: m.status[2].Swap(0),
		Status5xx: m.status[3].Swap(0),
		Failures:  m.failures.Swap(0),
		Bytes:     m.bytes.Swap(0),
		Ms25:      m.times[0].Swap(0),
		Ms50:      m.times[1].Swap(0),
		Ms100:     m.times[2].Swap(0),
		Ms200:     m.times[3].Swap(0),
		Ms400:     m.times[4].Swap(0),
		Ms800:     m.times[5].Swap(0),
		Ms1600:    m.times[6].Swap(0),
		Ms3200:    m.times[7].Swap(0),
		Ms6400:    m.times[8].Swap(0),
		MsMore:    m.times[9].Swap(0),
	}
}

func (m *Meter) add(count models.UsageCounts) {
	m.requests.Add(count.Requests)
	for i, number := range []int64{count.Status2xx, count.Status3xx, count.Status4xx, count.Status5xx} {
		m.status[i].Add(number)
	}
	m.failures.Add(count.Failures)
	m.bytes.Add(count.Bytes)
	for i, number := range timeCounts(&count) {
		m.times[i].Add(number)
	}
}

// timeCounts are the counts for each of timeLimits, and for longer times.
func timeCounts(count *models.UsageCounts) [10]int64 {
	return [10]int64{
		count.Ms25, count.Ms50, count.Ms100, count.Ms200, count.Ms400,
		count.Ms800, count.Ms1600, count.Ms3200, count.Ms6400, count.MsMore,
	}
}
