package usage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "usage.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.UsageDaily{}, &models.UsageHourly{}, &models.UsageTeamDaily{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestSaveAddsUp(t *testing.T) {
	db, ctx := newTestDB(t), context.Background()
	counter := NewCounter(db, true)
	key := Key{TeamID: 1, UserID: 2, Address: "shop"}
	meter, release := counter.Open(key)
	pooled, releasePooled := counter.Open(key)
	other, releaseOther := counter.Open(Key{TeamID: 2, UserID: 3})
	defer releaseOther()

	meter.answered(200, 10*time.Millisecond)
	meter.answered(101, time.Hour)
	pooled.answered(404, 25*time.Millisecond)
	counter.Save(ctx)
	counter.Save(ctx) // nothing new
	pooled.answered(503, time.Minute)
	other.CountBytes(7)

	// A database outage loses nothing, even for tunnels that close meanwhile.
	release()
	releasePooled()
	if err := db.Migrator().RenameTable("usage_hourly", "away"); err != nil {
		t.Fatal(err)
	}
	counter.Save(ctx)
	counter.Save(ctx)
	if err := db.Migrator().RenameTable("away", "usage_hourly"); err != nil {
		t.Fatal(err)
	}
	counter.Save(ctx)

	want := models.UsageCounts{Requests: 4, Status2xx: 2, Status4xx: 1, Status5xx: 1, Failures: 1, Ms25: 2, MsMore: 1}
	var days []models.UsageDaily
	db.Order("team_id").Find(&days)
	if len(days) != 2 || days[0].UsageCounts != want || days[0].Address != "shop" || days[0].UserID != 2 || days[1].Bytes != 7 {
		t.Fatalf("days: %+v", days)
	}
	if today := time.Now().UTC().Add(330 * time.Minute).Format(time.DateOnly); days[0].Day != today {
		t.Fatalf("day %s, want %s in India", days[0].Day, today)
	}
	var teams []models.UsageTeamDaily
	db.Order("team_id").Find(&teams)
	if len(teams) != 2 || teams[0].Bytes != 0 || teams[1].Bytes != 7 || teams[1].Day != days[0].Day {
		t.Fatalf("teams: %+v", teams)
	}
	var hours []models.UsageHourly
	db.Order("team_id").Find(&hours)
	if len(hours) < 2 || hours[0].TeamID != 1 {
		t.Fatalf("hours: %+v", hours)
	}
	if len(counter.meters) != 1 {
		t.Fatalf("closed tunnels keep %d meters", len(counter.meters)-1)
	}
}

func TestCleanUp(t *testing.T) {
	db, ctx := newTestDB(t), context.Background()
	now := time.Now().UTC()
	old, recent := now.AddDate(0, 0, -91).Format(time.DateOnly), now.AddDate(0, 0, -89).Format(time.DateOnly)
	add := func(team uint, day, address string, user uint, requests int64) {
		if err := db.Create(&models.UsageDaily{TeamID: team, Day: day, Address: address, UserID: user, UsageCounts: models.UsageCounts{Requests: requests, Bytes: 1, MsMore: 1}}).Error; err != nil {
			t.Fatal(err)
		}
	}
	add(1, old, models.UsageMerged, 0, 100)
	add(1, old, "a", 1, 1)
	add(1, old, "b", 1, 2)
	add(1, old, models.UsageTCP, 2, 4)
	add(2, old, "c", 3, 8)
	add(1, recent, "a", 1, 16)
	for _, age := range []time.Duration{time.Hour, 49 * time.Hour} {
		db.Create(&models.UsageHourly{TeamID: 1, Hour: now.Add(-age).Truncate(time.Hour), Address: "a", UserID: 1})
	}

	for range 2 {
		if err := CleanUp(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var days []models.UsageDaily
	db.Order("team_id, day").Find(&days)
	if len(days) != 3 ||
		days[0].Address != models.UsageMerged || days[0].Requests != 107 || days[0].Bytes != 4 || days[0].MsMore != 4 ||
		days[1].Address != "a" || days[1].Requests != 16 ||
		days[2].TeamID != 2 || days[2].Address != models.UsageMerged || days[2].Requests != 8 {
		t.Fatalf("days: %+v", days)
	}
	var hours int64
	db.Model(&models.UsageHourly{}).Count(&hours)
	if hours != 1 {
		t.Fatalf("%d hours left", hours)
	}
}
