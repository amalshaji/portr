package teamrules

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/usage"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPeriod(t *testing.T) {
	at := func(value string) time.Time {
		parsed, err := time.ParseInLocation("2006-01-02 15:04", value, usage.Zone(true))
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	for _, tt := range []struct{ name, anchor, now, start, end string }{
		{"paid until later this month", "2027-01-20 15:00", "2027-01-05 10:00", "2026-12-20 15:00", "2027-01-20 15:00"},
		{"paid until next month", "2027-02-05 15:00", "2027-01-05 16:00", "2027-01-05 15:00", "2027-02-05 15:00"},
		{"paid for a year", "2027-12-20 15:00", "2027-03-25 10:00", "2027-03-20 15:00", "2027-04-20 15:00"},
		{"renewal is late", "2027-01-05 15:00", "2027-01-08 10:00", "2027-01-05 15:00", "2027-02-05 15:00"},
		{"exactly at the end", "2027-01-05 15:00", "2027-01-05 15:00", "2027-01-05 15:00", "2027-02-05 15:00"},
		{"short month", "2027-03-31 15:00", "2027-03-10 10:00", "2027-02-28 15:00", "2027-03-31 15:00"},
		{"calendar month", "2026-01-01 00:00", "2027-01-31 23:59", "2027-01-01 00:00", "2027-02-01 00:00"},
	} {
		start, end := period(at(tt.anchor), at(tt.now).UTC())
		if !start.Equal(at(tt.start)) || !end.Equal(at(tt.end)) {
			t.Errorf("%s: %v to %v", tt.name, start, end)
		}
	}
}

func TestDataLimit(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "data.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Team{}, &models.Subscription{}, &models.Plan{}, &models.UsageTeamDaily{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(usage.Zone(true))
	until := now.AddDate(0, 0, 10).UTC()
	start, _ := period(until.In(usage.Zone(true)), now)
	day := func(offset int) string { return start.AddDate(0, 0, offset).Format(time.DateOnly) }
	for _, rows := range []any{
		&models.Plan{ID: models.PlanSolo, Name: "Solo", MaxDataGB: 10},
		&[]models.Team{{Name: "below", Slug: "below"}, {Name: "over", Slug: "over"}, {Name: "none", Slug: "none"}},
		&[]models.Subscription{
			{TeamID: 1, RazorpayID: "a", Plan: models.PlanSolo, Status: "active", StatusAt: now, PaidUntil: &until},
			{TeamID: 2, RazorpayID: "b", Plan: models.PlanSolo, Status: "active", StatusAt: now, PaidUntil: &until},
		},
		&[]models.UsageTeamDaily{
			{TeamID: 1, Day: day(-1), Bytes: 90 * gigabyte},
			{TeamID: 1, Day: day(0), Bytes: 4 * gigabyte},
			{TeamID: 1, Day: day(1), Bytes: 6*gigabyte - 1},
			{TeamID: 2, Day: day(0), Bytes: 10 * gigabyte},
			{TeamID: 3, Day: day(0), Bytes: 10 * gigabyte},
		},
	} {
		if err := db.Create(rows).Error; err != nil {
			t.Fatal(err)
		}
	}

	rules, err := Load(context.Background(), db, []uint{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	if got := rules[1]; got.Data.Used != 10*gigabyte-1 || got.Data.Limit != 10*gigabyte || got.RefuseTunnels() != nil {
		t.Errorf("below the limit: %+v, %v", got.Data, got.RefuseTunnels())
	}
	var refusal *Refusal
	if err := rules[2].RefuseTunnels(); !errors.As(err, &refusal) || refusal.Code != "data_limit" {
		t.Errorf("at the limit: %v", err)
	}
	if got := rules[3]; got.Data != nil || got.RefuseTunnels() != ErrNoPlan {
		t.Errorf("without a plan: %+v, %v", got.Data, got.RefuseTunnels())
	}
}

func TestDataOfManyTeams(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "many.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Team{}, &models.Subscription{}, &models.Plan{}, &models.UsageTeamDaily{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Plan{ID: models.PlanTeam, Name: "Team", MaxDataGB: 50}).Error; err != nil {
		t.Fatal(err)
	}
	const count = 1201
	teams, days, ids := make([]models.Team, count), make([]models.UsageTeamDaily, count), make([]uint, count)
	today := time.Now().In(usage.Zone(true)).Format(time.DateOnly)
	for i := range teams {
		ids[i] = uint(i + 1)
		teams[i].Slug, teams[i].GivenPlan = fmt.Sprint("team-", i), models.PlanTeam
		days[i] = models.UsageTeamDaily{TeamID: ids[i], Day: today, Bytes: int64(i + 1)}
	}
	if err := errors.Join(db.CreateInBatches(teams, 100).Error, db.CreateInBatches(days, 100).Error); err != nil {
		t.Fatal(err)
	}
	rules, err := Load(context.Background(), db, ids)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if rules[id].Data.Used != int64(id) {
			t.Fatalf("team %d used %d", id, rules[id].Data.Used)
		}
	}
}
