package usage

import (
	"context"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
)

func TestRead(t *testing.T) {
	db, ctx := newTestDB(t), context.Background()
	if err := db.AutoMigrate(&models.User{}); err != nil {
		t.Fatal(err)
	}
	user := models.User{Email: "dev@example.com"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	const left = 99 // someone whose account is gone
	// 20:00 UTC on the 14th is already the 15th in India.
	now := time.Date(2026, 3, 14, 20, 10, 0, 0, time.UTC)
	daily := func(team uint, day, address string, person uint, requests, bytes int64) {
		t.Helper()
		counts := models.UsageCounts{Requests: requests, Bytes: bytes, Ms100: requests}
		if err := db.Create(&models.UsageDaily{TeamID: team, Day: day, Address: address, UserID: person, UsageCounts: counts}).Error; err != nil {
			t.Fatal(err)
		}
	}
	daily(1, "2026-03-15", "shop", user.ID, 1, 10)
	daily(1, "2026-03-15", "api", left, 5, 10)
	daily(1, "2026-03-09", "shop", left, 10, 10)
	daily(1, "2026-03-15", models.UsageTCP, user.ID, 0, 1000)
	daily(1, "2026-03-08", "shop", user.ID, 100, 10)
	daily(1, "2026-03-02", "shop", user.ID, 200, 10)
	daily(1, "2026-03-01", "shop", user.ID, 5000, 10)
	daily(2, "2026-03-15", "shop", user.ID, 7000, 10)
	for hoursAgo, requests := range map[int]int64{0: 1, 23: 2, 24: 10, 47: 20, 48: 500} {
		hour := now.Truncate(time.Hour).Add(-time.Duration(hoursAgo) * time.Hour)
		if err := db.Create(&models.UsageHourly{TeamID: 1, Hour: hour, Address: "shop", UserID: 1, UsageCounts: models.UsageCounts{Requests: requests}}).Error; err != nil {
			t.Fatal(err)
		}
	}
	report := func(query Query) *Report {
		t.Helper()
		query.TeamID = 1
		report, err := read(ctx, db, now, india, query)
		if err != nil {
			t.Fatal(err)
		}
		return report
	}

	week := report(Query{Range: "7d", Group: "time"})
	if week.Total.Requests != 16 || week.Total.Bytes != 1030 || week.Before.Requests != 300 {
		t.Fatalf("week: total %+v, before %+v", week.Total, week.Before)
	}
	if len(week.Rows) != 7 || week.Rows[0].Requests != 10 || week.Rows[1].Requests != 0 || week.Rows[6].Requests != 6 ||
		week.Rows[6].Start.Format(time.RFC3339) != "2026-03-15T00:00:00+05:30" || !week.From.Equal(*week.Rows[0].Start) {
		t.Fatalf("days: %+v", week.Rows)
	}
	if month := report(Query{Range: "30d", Group: "time"}); month.Total.Requests != 5316 || len(month.Rows) != 30 {
		t.Fatalf("month: %+v", month.Total)
	}

	hours := report(Query{Range: "24h", Group: "time"})
	if hours.Total.Requests != 3 || hours.Before.Requests != 30 || len(hours.Rows) != 24 || hours.Rows[0].Requests != 2 || hours.Rows[23].Requests != 1 {
		t.Fatalf("24 hours: %+v", hours)
	}

	addresses := report(Query{Range: "7d", Group: "address"})
	if addresses.RowCount != 3 || *addresses.Rows[0].Address != "shop" || addresses.Rows[0].Requests != 11 || *addresses.Rows[2].Address != models.UsageTCP {
		t.Fatalf("addresses: %+v", addresses.Rows)
	}
	people := report(Query{Range: "7d", Group: "person"})
	if people.RowCount != 2 || people.Rows[0].Person.ID != left || people.Rows[0].Person.Email != "" || people.Rows[1].Person.Email != user.Email {
		t.Fatalf("people: %+v", people.Rows)
	}
	tcp, shop := models.UsageTCP, "shop"
	if only := report(Query{Range: "7d", Group: "person", Address: &tcp}); only.Total.Bytes != 1000 || only.Total.Requests != 0 || only.Total.TypicalMs != nil {
		t.Fatalf("tcp: %+v", only.Total)
	}
	if only := report(Query{Range: "7d", Group: "time", Address: &shop}); only.Total.Requests != 11 || only.Before.Requests != 300 {
		t.Fatalf("shop: %+v", only)
	}
	for _, query := range []Query{{Range: "1y", Group: "time"}, {Range: "7d", Group: "visitor"}} {
		if _, err := read(ctx, db, now, india, query); err == nil {
			t.Errorf("%+v was accepted", query)
		}
	}
}

func TestTypicalTime(t *testing.T) {
	for _, tt := range []struct {
		counts models.UsageCounts
		want   int64
	}{
		{models.UsageCounts{Ms25: 1}, 12},
		{models.UsageCounts{Ms100: 4}, 75},
		{models.UsageCounts{Ms25: 1, Ms50: 98, MsMore: 1}, 37},
		{models.UsageCounts{Ms25: 1, MsMore: 5}, 6400},
	} {
		if got := typical(&tt.counts); got == nil || *got != tt.want {
			t.Errorf("%+v: %v, want %d", tt.counts, got, tt.want)
		}
	}
}
