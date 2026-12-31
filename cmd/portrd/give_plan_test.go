package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestStaffCommandsForTeams(t *testing.T) {
	database, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "plans.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&models.Team{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Acme", "Other"} {
		if err := database.Create(&models.Team{Name: name}).Error; err != nil {
			t.Fatal(err)
		}
	}
	today := time.Now().UTC().Format(time.DateOnly)
	for _, tt := range []struct {
		team, plan, lastDay string
		ok                  bool
	}{
		{"nobody", "team", "", false},
		{"acme", "gold", "", false},
		{"acme", "team", "tomorrow", false},
		{"acme", "team", "2020-01-01", false},
		{"acme", "solo", "", true},
		{"acme", "none", "", true},
		{"acme", "team", today, true},
	} {
		if err := givePlan(context.Background(), database, tt.team, tt.plan, tt.lastDay); (err == nil) != tt.ok {
			t.Fatalf("%+v: %v", tt, err)
		}
	}
	var acme, other models.Team
	database.First(&acme, "slug = ?", "acme")
	database.First(&other, "slug = ?", "other")
	if acme.GivenPlan != models.PlanTeam || acme.GivenPlanUntil == nil || !acme.GivenPlanUntil.After(time.Now()) {
		t.Fatalf("acme = %+v", acme)
	}
	if other.GivenPlan != "" {
		t.Fatalf("another team got the plan: %+v", other)
	}

	limit := func() *int {
		var team models.Team
		database.First(&team, "slug = ?", "acme")
		return team.ReservedSubdomainLimit
	}
	if err := setSubdomainLimit(context.Background(), database, "acme", "250"); err != nil || limit() == nil || *limit() != 250 {
		t.Fatalf("limit = %v, error %v", limit(), err)
	}
	if err := setSubdomainLimit(context.Background(), database, "acme", "many"); err == nil {
		t.Fatal("expected a word to be refused")
	}
	if err := setSubdomainLimit(context.Background(), database, "acme", "default"); err != nil || limit() != nil {
		t.Fatalf("limit = %v, error %v", limit(), err)
	}
}
