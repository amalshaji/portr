package services

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
)

func TestTunnelLoginAddresses(t *testing.T) {
	d := newCustomDomainTest(t, true)
	if err := d.db.AutoMigrate(&models.Connection{}, &models.TunnelLoginCode{}); err != nil {
		t.Fatal(err)
	}
	var owner models.TeamUser
	if err := d.db.Where("team_id = ?", d.teams[0].ID).First(&owner).Error; err != nil {
		t.Fatal(err)
	}
	subdomain := "acme"
	open := models.NewConnection(models.ConnectionTypeHTTP, &subdomain, &owner)
	open.Status = models.ConnectionStatusActive
	var reservation models.SubdomainReservation
	if err := d.db.Where("subdomain = 'acme'").First(&reservation).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, row := range []any{open,
		&models.CustomDomain{TeamID: d.teams[0].ID, Domain: "dev.acme.com", ReservationID: &reservation.ID, Token: "a", VerifiedAt: &now},
		&models.CustomDomain{TeamID: d.teams[0].ID, Domain: "new.acme.com", ReservationID: &reservation.ID, Token: "b"},
		&models.CustomDomain{TeamID: d.teams[0].ID, Domain: "old.acme.com", Token: "c", VerifiedAt: &now},
	} {
		if err := d.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	service := NewTunnelLoginService(d.db, d.config)
	challenge := strings.Repeat("a", 64)
	for host, want := range map[string]string{
		"acme.portr.space:8001":     "https://acme.portr.space:8001",
		"Dev.Acme.com":              "https://dev.acme.com",
		"new.acme.com":              "", // no CNAME record found yet
		"old.acme.com":              "", // its subdomain was released
		"rival.portr.space:8001":    "",
		"acme.portr.space.evil.com": "",
		"app.portr.dev":             "",
		"":                          "",
	} {
		address, err := service.Authorize(context.Background(), owner.UserID, host, challenge, "/a?b=1")
		if want == "" {
			if !errors.Is(err, ErrTunnelNotForYou) {
				t.Errorf("%q: %q, %v", host, address, err)
			}
			continue
		}
		parsed, parseErr := url.Parse(address)
		if err != nil || parseErr != nil || parsed.Scheme+"://"+parsed.Host != want || parsed.Query().Get("next") != "/a?b=1" || parsed.Query().Get("code") == "" {
			t.Errorf("%q: %q, %v", host, address, err)
		}
	}
	if _, err := service.Authorize(context.Background(), owner.UserID, "acme.portr.space:8001", "short", "/"); !errors.Is(err, ErrTunnelLoginInvalid) {
		t.Errorf("broken challenge: %v", err)
	}
}
