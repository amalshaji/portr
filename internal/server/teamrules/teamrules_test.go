package teamrules

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestLoadPicksThePlanInForce(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "rules.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Team{}, &models.Subscription{}); err != nil {
		t.Fatal(err)
	}
	day := 24 * time.Hour
	in := func(d time.Duration) *time.Time { at := time.Now().UTC().Add(d); return &at }
	paid := func(plan, status string, until *time.Time) models.Subscription {
		return models.Subscription{Plan: plan, Status: status, StatusAt: time.Now().UTC(), PaidUntil: until}
	}
	solo, team := models.PlanSolo, models.PlanTeam

	tests := []struct {
		name  string
		team  models.Team
		paid  []models.Subscription
		plan  string
		given bool
	}{
		{name: "nothing"},
		{name: "given without an end", team: models.Team{GivenPlan: solo}, plan: solo, given: true},
		{name: "given for a while", team: models.Team{GivenPlan: team, GivenPlanUntil: in(day)}, plan: team, given: true},
		{name: "given time is over", team: models.Team{GivenPlan: team, GivenPlanUntil: in(-time.Minute)}},
		{name: "paid", paid: []models.Subscription{paid(team, "active", in(day))}, plan: team},
		{name: "never charged", paid: []models.Subscription{paid(team, "authenticated", nil)}},
		{name: "cancelled but paid", paid: []models.Subscription{paid(solo, "cancelled", in(day))}, plan: solo},
		{name: "cancelled and over", paid: []models.Subscription{paid(solo, "cancelled", in(-time.Minute))}},
		{name: "renewal is a little late", paid: []models.Subscription{paid(solo, "pending", in(-6*day))}, plan: solo},
		{name: "renewal never came", paid: []models.Subscription{paid(solo, "halted", in(-8*day))}},
		{name: "bigger plan is paid", team: models.Team{GivenPlan: solo}, paid: []models.Subscription{paid(team, "active", in(day))}, plan: team},
		{name: "bigger plan is given", team: models.Team{GivenPlan: team}, paid: []models.Subscription{paid(solo, "active", in(day))}, plan: team, given: true},
		{name: "changing plans", paid: []models.Subscription{paid(team, "cancelled", in(day)), paid(solo, "active", in(30*day))}, plan: team},
	}
	ids := make([]uint, len(tests))
	for i := range tests {
		tests[i].team.Name = tests[i].name
		if err := db.Create(&tests[i].team).Error; err != nil {
			t.Fatal(err)
		}
		ids[i] = tests[i].team.ID
		for j, subscription := range tests[i].paid {
			subscription.TeamID = ids[i]
			subscription.RazorpayID = tests[i].name + string(rune('a'+j))
			if err := db.Create(&subscription).Error; err != nil {
				t.Fatal(err)
			}
		}
	}

	rules, err := Load(context.Background(), db, append(ids, 999))
	if err != nil {
		t.Fatal(err)
	}
	for i, tt := range tests {
		got := rules[ids[i]]
		if got.Plan != tt.plan || got.PlanGiven != tt.given {
			t.Errorf("%s: plan %q, given %v", tt.name, got.Plan, got.PlanGiven)
		}
		if refused := Refused(rules, ids[i]); errors.Is(refused, ErrNoPlan) != (tt.plan == "") {
			t.Errorf("%s: refused = %v", tt.name, refused)
		}
	}
	if err := Refused(rules, 999); !errors.Is(err, ErrNoTeam) {
		t.Errorf("missing team: %v", err)
	}
}
