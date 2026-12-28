package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
)

type sentMail struct{ to []string }

func (m *sentMail) Send(_ context.Context, to, _, _ string) error {
	m.to = append(m.to, to)
	return nil
}

type customDomainTest struct {
	*CustomDomainService
	t       *testing.T
	records map[string]string
	dnsErr  error
	mail    *sentMail
	teams   []models.Team
}

// newCustomDomainTest has two teams. Each reserved a subdomain: acme and rival.
func newCustomDomainTest(t *testing.T, hosted bool) *customDomainTest {
	t.Helper()
	db := newAutoSignupServiceTestDB(t)
	if err := db.AutoMigrate(&models.SubdomainReservation{}, &models.CustomDomain{}, &models.Plan{}, &models.Subscription{}, &models.UsageTeamDaily{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Plan{ID: models.PlanTeam, Name: "Team", MaxCustomDomains: 100}).Error; err != nil {
		t.Fatal(err)
	}
	d := &customDomainTest{
		CustomDomainService: NewCustomDomainService(db, &serverConfig.AdminConfig{
			Hosted: hosted, Domain: "app.portr.dev", TunnelDomain: "portr.space:8001",
		}),
		t: t, records: map[string]string{}, mail: &sentMail{},
	}
	d.mailer = d.mail
	d.lookupCNAME = func(_ context.Context, name string) (string, error) {
		if d.dnsErr != nil {
			return "", d.dnsErr
		}
		if d.records[name] == "" {
			return "", nil
		}
		return d.records[name] + ".", nil
	}
	for _, name := range []string{"Acme", "Rival"} {
		team, owner := models.Team{Name: name}, models.User{Email: strings.ToLower(name) + "@example.com"}
		if err := errors.Join(
			db.Create(&team).Error,
			db.Create(&owner).Error,
			db.Create(&models.TeamUser{TeamID: team.ID, UserID: owner.ID, Role: models.RoleOwner}).Error,
			db.Create(&models.SubdomainReservation{TeamID: team.ID, Subdomain: strings.ToLower(name)}).Error,
		); err != nil {
			t.Fatal(err)
		}
		d.teams = append(d.teams, team)
	}
	return d
}

func (d *customDomainTest) add(team int, name string) *models.CustomDomain {
	d.t.Helper()
	domain, err := d.Add(context.Background(), d.teams[team].ID, name, strings.ToLower(d.teams[team].Name))
	if err != nil {
		d.t.Fatalf("add %q: %v", name, err)
	}
	return domain
}

func (d *customDomainTest) verify(team int, domain *models.CustomDomain, want error) {
	d.t.Helper()
	if _, err := d.Verify(context.Background(), d.teams[team].ID, domain.ID); !errors.Is(err, want) {
		d.t.Fatalf("verify = %v, want %v", err, want)
	}
}

func (d *customDomainTest) expect(domain *models.CustomDomain, status string) {
	d.t.Helper()
	var now models.CustomDomain
	if err := d.db.First(&now, domain.ID).Error; err != nil {
		d.t.Fatal(err)
	}
	if now.Status() != status {
		d.t.Fatalf("%s is %s, want %s", domain.Domain, now.Status(), status)
	}
}

func TestCustomDomains_BelongToWhoeverControlsTheRecord(t *testing.T) {
	d := newCustomDomainTest(t, true)
	acme, rival := d.add(0, " Dev.Customer.com. "), d.add(1, "dev.customer.com")
	if want := acme.Token + ".domains.portr.space"; acme.Domain != "dev.customer.com" || d.Target(acme) != want {
		t.Fatalf("%q points to %q, want %q", acme.Domain, d.Target(acme), want)
	}
	d.verify(0, acme, ErrCNAMEMissing)
	d.records["dev.customer.com"] = "acme.portr.space"
	d.verify(0, acme, ErrCNAMEMissing)

	// The other team's request neither blocks nor takes the address.
	d.records["dev.customer.com"] = strings.ToUpper(d.Target(acme))
	d.verify(1, acme, ErrDomainNotFound)
	d.verify(1, rival, ErrCNAMEMissing)
	d.verify(0, acme, nil)
	d.verify(1, rival, ErrCNAMEMissing)
	d.expect(acme, models.CustomDomainActive)
	d.expect(rival, models.CustomDomainWaiting)

	// Moving the record moves the address.
	d.records["dev.customer.com"] = d.Target(rival)
	d.verify(1, rival, nil)
	d.expect(rival, models.CustomDomainActive)
	d.expect(acme, models.CustomDomainWaiting)

	// Once given up, the record left behind proves nothing.
	if err := d.Remove(context.Background(), d.teams[0].ID, rival.ID); !errors.Is(err, ErrDomainNotFound) {
		t.Fatalf("removed another team's address: %v", err)
	}
	if err := d.Remove(context.Background(), d.teams[1].ID, rival.ID); err != nil {
		t.Fatal(err)
	}
	d.verify(1, d.add(1, "dev.customer.com"), ErrCNAMEMissing)
	d.verify(0, acme, ErrCNAMEMissing)
}

func TestCustomDomains_Recheck(t *testing.T) {
	d := newCustomDomainTest(t, true)
	domain := d.add(0, "dev.customer.com")
	d.records["dev.customer.com"] = d.Target(domain)
	d.verify(0, domain, nil)
	recheck := func(status string, mails int) {
		t.Helper()
		d.db.Model(&models.CustomDomain{}).Where("id = ?", domain.ID).Update("checked_at", time.Now().UTC().Add(-2*time.Hour))
		if err := d.Recheck(context.Background()); err != nil {
			t.Fatal(err)
		}
		d.expect(domain, status)
		if len(d.mail.to) != mails {
			t.Fatalf("mails to %v, want %d", d.mail.to, mails)
		}
	}
	failFor := func(ago time.Duration) {
		d.db.Model(&models.CustomDomain{}).Where("id = ?", domain.ID).Update("failing_since", time.Now().UTC().Add(-ago))
	}

	recheck(models.CustomDomainActive, 0)
	d.dnsErr = errors.New("timeout")
	recheck(models.CustomDomainActive, 0)
	d.dnsErr = nil

	delete(d.records, "dev.customer.com")
	recheck(models.CustomDomainFailing, 1)
	if d.mail.to[0] != "acme@example.com" {
		t.Fatalf("warned %v", d.mail.to)
	}
	recheck(models.CustomDomainFailing, 1)
	failFor(23 * time.Hour)
	recheck(models.CustomDomainFailing, 1)
	d.records["dev.customer.com"] = d.Target(domain)
	recheck(models.CustomDomainActive, 1)

	delete(d.records, "dev.customer.com")
	recheck(models.CustomDomainFailing, 2)
	failFor(25 * time.Hour)
	recheck(models.CustomDomainWaiting, 2)
	// It does not come back by itself.
	d.records["dev.customer.com"] = d.Target(domain)
	recheck(models.CustomDomainWaiting, 2)
}

func TestCustomDomains_Names(t *testing.T) {
	for _, hosted := range []bool{true, false} {
		t.Run(fmt.Sprint("hosted=", hosted), func(t *testing.T) {
			d := newCustomDomainTest(t, hosted)
			// A company that runs its own server may use its other names.
			var sibling error
			if hosted {
				sibling = ErrPortrDomain
			}
			for name, want := range map[string]error{
				"customer.com":          ErrBareDomain,
				"customer.co.in":        ErrBareDomain,
				"co.in":                 ErrBareDomain,
				"dev.customer.co.in":    nil,
				"a.b.customer.com":      nil,
				"*.customer.com":        ErrInvalidDomain,
				"127.0.0.1":             ErrInvalidDomain,
				"dev.customer.com:80":   ErrInvalidDomain,
				"https://customer.com/": ErrInvalidDomain,
				"portr.space":           ErrPortrDomain,
				"x.portr.space":         ErrPortrDomain,
				"app.portr.dev":         ErrPortrDomain,
				"x.app.portr.dev":       ErrPortrDomain,
				"docs.portr.dev":        sibling,
				"notportr.space.com":    nil,
				"dev.notportr.dev":      nil,
			} {
				if _, err := d.Add(context.Background(), d.teams[0].ID, name, "acme"); !errors.Is(err, want) {
					t.Errorf("%q: %v, want %v", name, err, want)
				}
			}
			if _, err := d.Add(context.Background(), d.teams[0].ID, "dev.customer.co.in", "acme"); !errors.Is(err, ErrDomainExists) {
				t.Errorf("twice: %v", err)
			}
			if _, err := d.Add(context.Background(), d.teams[0].ID, "other.customer.com", "rival"); !errors.Is(err, ErrNotReserved) {
				t.Errorf("another team's subdomain: %v", err)
			}
		})
	}
}
