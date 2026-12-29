package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
)

func TestCreateConnectionWaitsForThePersonsOldTunnelToClose(t *testing.T) {
	db := newAutoSignupServiceTestDB(t)
	if err := db.AutoMigrate(&models.Connection{}, &models.SubdomainReservation{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	team := createInviteTeam(t, db, "Default Team")
	person := createInviteActor(t, db, team, "one@example.com", false, models.RoleMember)
	other := createInviteActor(t, db, team, "two@example.com", false, models.RoleMember)
	service := NewConnectionService(db, false, "")
	subdomain := "app"
	create := func(teamUser *models.TeamUser) (*models.Connection, error) {
		return service.Create(context.Background(), teamUser, models.ConnectionTypeHTTP, &subdomain, "")
	}
	setStatus := func(id, status string) {
		if err := db.Model(&models.Connection{}).Where("id = ?", id).Update("status", status).Error; err != nil {
			t.Errorf("set status: %v", err)
		}
	}

	old, err := create(person)
	if err != nil {
		t.Fatalf("first tunnel: %v", err)
	}
	setStatus(old.ID, models.ConnectionStatusActive)

	started := time.Now()
	if _, err := create(other); !errors.Is(err, ErrSubdomainInUse) {
		t.Fatalf("someone else's tunnel: got %v, want ErrSubdomainInUse", err)
	}
	if waited := time.Since(started); waited >= ownTunnelClosingWait {
		t.Fatalf("someone else waited %s to be refused", waited)
	}

	if _, err := create(person); !errors.Is(err, ErrSubdomainInUse) {
		t.Fatalf("tunnel still open: got %v, want ErrSubdomainInUse", err)
	}

	closed := make(chan struct{})
	go func() {
		defer close(closed)
		time.Sleep(3 * ownTunnelClosingCheck)
		setStatus(old.ID, models.ConnectionStatusClosed)
	}()
	next, err := create(person)
	<-closed
	if err != nil {
		t.Fatalf("restarted tunnel: %v", err)
	}
	if next.ID == old.ID {
		t.Fatal("a restarted client got its old connection back")
	}
}
