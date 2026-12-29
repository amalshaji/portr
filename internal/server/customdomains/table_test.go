package customdomains

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestTable(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "domains.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Team{}, &models.TeamUser{}, &models.SubdomainReservation{}, &models.CustomDomain{}); err != nil {
		t.Fatal(err)
	}
	create := func(row any) {
		t.Helper()
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	acme, other := &models.Team{Name: "Acme"}, &models.Team{Name: "Other"}
	create(acme)
	create(other)
	shop := &models.SubdomainReservation{TeamID: acme.ID, Subdomain: "Shop"}
	create(shop)
	now, dayAgo := time.Now().UTC(), time.Now().UTC().Add(-23*time.Hour)
	add := func(name string, team *models.Team, reservation *uint, verified, failing *time.Time) *models.CustomDomain {
		row := &models.CustomDomain{TeamID: team.ID, Domain: name, ReservationID: reservation, Token: name + team.Name, VerifiedAt: verified, FailingSince: failing}
		create(row)
		return row
	}
	add("dev.customer.com", acme, &shop.ID, &now, nil)
	add("dev.customer.com", other, nil, nil, nil)
	add("failing.customer.com", acme, &shop.ID, &now, &dayAgo)
	add("waiting.customer.com", acme, &shop.ID, nil, nil)
	add("released.customer.com", acme, nil, &now, nil)
	add("foreign.customer.com", other, &shop.ID, &now, nil)

	ctx := context.Background()
	table := New(db)
	if _, _, ok := table.Find("dev.customer.com"); ok {
		t.Fatal("found a domain before loading")
	}
	if err := table.Load(ctx); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]struct {
		teamID    uint
		subdomain string
		ok        bool
	}{
		"dev.customer.com":      {acme.ID, "shop", true},
		"failing.customer.com":  {acme.ID, "shop", true},
		"released.customer.com": {acme.ID, "", true},
		"foreign.customer.com":  {other.ID, "", true}, // never another team's subdomain
		"waiting.customer.com":  {},
		"customer.com":          {},
		"x.dev.customer.com":    {},
	} {
		teamID, subdomain, ok := table.Find(name)
		if teamID != want.teamID || subdomain != want.subdomain || ok != want.ok {
			t.Errorf("%s: %d %q %v, want %+v", name, teamID, subdomain, ok, want)
		}
		if allowed, err := table.MayHaveCertificate(ctx, name); err != nil || allowed != want.ok {
			t.Errorf("certificate for %s: %v %v", name, allowed, err)
		}
	}

	// A domain works as soon as it is verified, but made-up names cause no more
	// than one read a second.
	add("new.customer.com", acme, &shop.ID, &now, nil)
	table.triedAt = time.Now()
	if allowed, err := table.MayHaveCertificate(ctx, "new.customer.com"); err != nil || allowed {
		t.Fatalf("read again at once: %v %v", allowed, err)
	}
	table.triedAt = time.Now().Add(-reloadPause)
	if allowed, err := table.MayHaveCertificate(ctx, "new.customer.com"); err != nil || !allowed {
		t.Fatalf("new domain: %v %v", allowed, err)
	}

	if err := db.Delete(acme).Error; err != nil {
		t.Fatal(err)
	}
	if err := table.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := table.Find("dev.customer.com"); ok {
		t.Fatal("a deleted team keeps its domain")
	}

	// Known domains do not need the database. For the rest it cannot tell.
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	table.triedAt = time.Time{}
	if allowed, err := table.MayHaveCertificate(ctx, "foreign.customer.com"); err != nil || !allowed {
		t.Fatalf("known domain without a database: %v %v", allowed, err)
	}
	for range 2 {
		if allowed, err := table.MayHaveCertificate(ctx, "unknown.customer.com"); err == nil || allowed {
			t.Fatalf("unknown domain without a database: %v %v", allowed, err)
		}
	}
	if _, _, ok := table.Find("foreign.customer.com"); !ok {
		t.Fatal("a failed read forgot the domains")
	}
}
