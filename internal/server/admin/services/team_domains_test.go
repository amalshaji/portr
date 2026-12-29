package services

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
)

type teamDomainTest struct {
	*TeamDomainService
	t       *testing.T
	records map[string][]string
	dnsErr  error
	teams   []models.Team
}

func newTeamDomainTest(t *testing.T) *teamDomainTest {
	db := newAutoSignupServiceTestDB(t)
	if err := db.AutoMigrate(&models.TeamDomain{}, &models.TeamRemoval{}, &models.Plan{}, &models.Subscription{}, &models.UsageTeamDaily{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Plan{ID: models.PlanTeam, Name: "Team", MaxPeople: 10}).Error; err != nil {
		t.Fatal(err)
	}
	d := &teamDomainTest{TeamDomainService: NewTeamDomainService(db, nil), t: t, records: map[string][]string{}}
	d.lookupTXT = func(_ context.Context, name string) ([]string, error) {
		if d.dnsErr != nil {
			return nil, d.dnsErr
		}
		if d.records[name] == nil {
			return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
		}
		return d.records[name], nil
	}
	for _, name := range []string{"Acme", "Rival"} {
		team := models.Team{Name: name}
		if err := db.Create(&team).Error; err != nil {
			t.Fatal(err)
		}
		d.teams = append(d.teams, team)
	}
	return d
}

func (d *teamDomainTest) add(team int, name string) *models.TeamDomain {
	d.t.Helper()
	domain, err := d.Add(context.Background(), d.teams[team].ID, name)
	if err != nil {
		d.t.Fatalf("add %q: %v", name, err)
	}
	return domain
}

func (d *teamDomainTest) verify(team int, domain *models.TeamDomain, want error) {
	d.t.Helper()
	if _, err := d.Verify(context.Background(), d.teams[team].ID, domain.ID); !errors.Is(err, want) {
		d.t.Fatalf("verify = %v, want %v", err, want)
	}
}

func (d *teamDomainTest) open(email string) []string {
	d.t.Helper()
	teams, err := d.Open(context.Background(), &models.User{Email: email})
	if err != nil {
		d.t.Fatal(err)
	}
	names := []string{}
	for _, team := range teams {
		names = append(names, team.Name)
	}
	return names
}

func TestTeamDomains_NeedTheTeamsOwnRecord(t *testing.T) {
	d, ctx := newTeamDomainTest(t), context.Background()
	acme, rival := d.add(0, " @Example.com. "), d.add(1, "example.com")
	if acme.Domain != "example.com" || acme.Record() == rival.Record() {
		t.Fatalf("acme %+v, rival %+v", acme, rival)
	}

	d.verify(0, acme, ErrRecordNotFound)
	if err := d.SetEnabled(ctx, d.teams[0].ID, true); !errors.Is(err, ErrNoVerifiedDomain) {
		t.Fatalf("enabled without a record: %v", err)
	}

	d.records["example.com."] = []string{"v=spf1 -all", acme.Record()}
	d.verify(1, acme, ErrDomainNotFound)
	d.verify(1, rival, ErrRecordNotFound)
	if err := d.SetEnabled(ctx, d.teams[1].ID, true); !errors.Is(err, ErrNoVerifiedDomain) {
		t.Fatalf("another team's record counted: %v", err)
	}
	d.verify(0, acme, nil)
	if names := d.open("dev@example.com"); len(names) != 0 {
		t.Fatalf("open before it is turned on: %v", names)
	}
	if err := d.SetEnabled(ctx, d.teams[0].ID, true); err != nil {
		t.Fatal(err)
	}

	// Turning it on in the database is not enough without a record.
	d.db.Model(&models.Team{}).Where("id = ?", d.teams[1].ID).Update("auto_signup", true)
	for email, want := range map[string]string{
		"dev@example.com":     "[Acme]",
		"Dev@EXAMPLE.com":     "[Acme]",
		"dev@sub.example.com": "[]",
		"dev@notexample.com":  "[]",
		"nothing":             "[]",
	} {
		if got := fmt.Sprint(d.open(email)); got != want {
			t.Errorf("%s: open teams %s, want %s", email, got, want)
		}
	}
}

func TestTeamDomains_Recheck(t *testing.T) {
	d, ctx := newTeamDomainTest(t), context.Background()
	domain := d.add(0, "example.com")
	d.records["example.com."] = []string{domain.Record()}
	d.verify(0, domain, nil)
	if err := d.SetEnabled(ctx, d.teams[0].ID, true); err != nil {
		t.Fatal(err)
	}
	recheck := func(foundAgo time.Duration, want string) {
		t.Helper()
		at := time.Now().UTC().Add(-foundAgo)
		d.db.Model(&models.TeamDomain{}).Where("id = ?", domain.ID).Updates(map[string]any{"found_at": at, "checked_at": at})
		if err := d.Recheck(ctx); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(d.open("dev@example.com")); got != want {
			t.Fatalf("found %v ago: open teams %s, want %s", foundAgo, got, want)
		}
	}

	recheck(25*time.Hour, "[Acme]")
	// An outage does not count as a missing record for a week.
	d.dnsErr = errors.New("timeout")
	recheck(6*24*time.Hour, "[Acme]")
	recheck(8*24*time.Hour, "[]")

	d.dnsErr, d.records = nil, map[string][]string{}
	recheck(23*time.Hour, "[Acme]")
	recheck(25*time.Hour, "[]")
	var after models.TeamDomain
	d.db.First(&after, domain.ID)
	if after.FoundAt != nil {
		t.Fatal("a missing record still counts")
	}
}

func TestTeamDomains_Add(t *testing.T) {
	d, ctx := newTeamDomainTest(t), context.Background()
	for name, want := range map[string]error{
		"":                ErrInvalidDomain,
		"localhost":       ErrInvalidDomain,
		"10.0.0.1":        ErrInvalidDomain,
		"-a.example.com":  ErrInvalidDomain,
		"a_b.example.com": ErrInvalidDomain,
		"Gmail.com":       ErrPublicEmailDomain,
	} {
		if _, err := d.Add(ctx, d.teams[0].ID, name); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", name, err, want)
		}
	}
	for n := range teamDomainLimit {
		d.add(0, fmt.Sprintf("a%d.example.co.in", n))
	}
	if _, err := d.Add(ctx, d.teams[0].ID, "a0.example.co.in"); !errors.Is(err, ErrDomainExists) {
		t.Errorf("twice: %v", err)
	}
	if _, err := d.Add(ctx, d.teams[0].ID, "one.more.com"); !errors.Is(err, ErrTooManyDomains) {
		t.Errorf("over the limit: %v", err)
	}
}
