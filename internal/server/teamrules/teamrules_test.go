package teamrules

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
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
	if err := db.AutoMigrate(&models.Team{}, &models.Subscription{}, &models.Plan{}, &models.UsageTeamDaily{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]models.Plan{
		{ID: models.PlanSolo, Name: "Solo", MaxPeople: 1, MaxHTTPTunnels: 3, MaxTCPTunnels: 1, MaxCustomDomains: 1, MaxDataGB: 10},
		{ID: models.PlanTeam, Name: "Team", MaxPeople: 10, MaxHTTPTunnels: 20, MaxTCPTunnels: 5, MaxCustomDomains: 1, MaxDataGB: 50},
	}).Error; err != nil {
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
	// A team can bring in its people before it chooses a plan.
	if limits := rules[ids[0]].Limits; limits.MaxPeople != 10 {
		t.Errorf("limits without a plan: %+v", limits)
	}
	if err := Refused(rules, 999); !errors.Is(err, ErrNoTeam) {
		t.Errorf("missing team: %v", err)
	}
}

func TestRefusalsSayHowToGetMore(t *testing.T) {
	solo := Rules{Plan: models.PlanSolo, Limits: models.Plan{Name: "Solo", MaxPeople: 1, MaxHTTPTunnels: 3, MaxTCPTunnels: 1, MaxCustomDomains: 1}}
	team := Rules{Plan: models.PlanTeam, Limits: models.Plan{Name: "Team", MaxPeople: 10, MaxHTTPTunnels: 20, MaxTCPTunnels: 5, MaxCustomDomains: 1}}
	for _, err := range []error{
		solo.RefuseTunnel("http", 2), solo.RefuseTunnel("tcp", 0), solo.RefusePerson(0), solo.RefuseCustomDomain(0),
		team.RefuseTunnel("http", 19), team.RefusePerson(9), Rules{}.RefuseTunnel("tcp", 1000),
	} {
		if err != nil {
			t.Errorf("refused within the limit: %v", err)
		}
	}
	for want, err := range map[string]error{
		"The Solo plan allows 3 HTTP tunnels at once. The team's owner can move to the Team plan in the dashboard": solo.RefuseTunnel("http", 3),
		"The Solo plan allows 1 TCP tunnel at once. The team's owner can move to the Team plan in the dashboard":   solo.RefuseTunnel("tcp", 1),
		"The Solo plan allows 1 person. The team's owner can move to the Team plan in the dashboard":               solo.RefusePerson(1),
		"The Solo plan allows 1 custom domain. Contact support if your team needs more":                            solo.RefuseCustomDomain(1),
		"The Team plan allows 10 people. Contact support if your team needs more":                                  team.RefusePerson(10),
	} {
		if err == nil || err.Error() != want {
			t.Errorf("got %v, want %s", err, want)
		}
	}
}

func TestRefusalsNameTheSupportAddress(t *testing.T) {
	t.Setenv("PORTR_SUPPORT_EMAIL", " help@example.com ")
	team := Rules{Plan: models.PlanTeam, Limits: models.Plan{Name: "Team", MaxPeople: 10, MaxDataGB: 50}, Data: &Data{Used: 1, Limit: 1}}
	suspended := Rules{Suspended: true}.RefuseTunnels()
	if !errors.Is(suspended, ErrSuspended) || errors.Is(suspended, ErrNoPlan) {
		t.Errorf("not recognised as suspended: %v", suspended)
	}
	for _, err := range []error{suspended, team.RefusePerson(10), team.RefuseTunnels()} {
		if !strings.Contains(err.Error(), "Write to help@example.com") {
			t.Errorf("no address in %q", err)
		}
	}
}
