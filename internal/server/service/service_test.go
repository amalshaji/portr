package service

import (
	"context"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	serverdb "github.com/amalshaji/portr/internal/server/db"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestCloseAllActiveConnectionsReconcilesStartupState(t *testing.T) {
	database, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	if err := database.AutoMigrate(&serverdb.Connection{}); err != nil {
		t.Fatalf("migrate database: %v", err)
	}
	connections := []serverdb.Connection{
		{ID: "stale-http", Type: "http", Status: "active"},
		{ID: "stale-tcp", Type: "tcp", Status: "active"},
		{ID: "reserved", Type: "http", Status: "reserved"},
	}
	if err := database.Create(&connections).Error; err != nil {
		t.Fatalf("create connections: %v", err)
	}

	service := New(&serverdb.Db{Conn: database})
	if err := service.CloseAllActiveConnections(context.Background()); err != nil {
		t.Fatalf("reconcile active connections: %v", err)
	}

	for _, id := range []string{"stale-http", "stale-tcp"} {
		var connection serverdb.Connection
		if err := database.First(&connection, "id = ?", id).Error; err != nil {
			t.Fatalf("load %s: %v", id, err)
		}
		if connection.Status != "closed" || connection.ClosedAt == nil {
			t.Fatalf("expected %s closed, status=%q closed_at=%v", id, connection.Status, connection.ClosedAt)
		}
	}

	var reserved serverdb.Connection
	if err := database.First(&reserved, "id = ?", "reserved").Error; err != nil {
		t.Fatalf("load reserved: %v", err)
	}
	if reserved.Status != "reserved" || reserved.ClosedAt != nil {
		t.Fatalf("reserved connection changed: status=%q closed_at=%v", reserved.Status, reserved.ClosedAt)
	}
}

func newAccessTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	database, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	if err := database.AutoMigrate(&serverdb.Connection{}, &serverdb.TeamUser{}); err != nil {
		t.Fatalf("migrate database: %v", err)
	}
	if err := database.Exec(`CREATE TABLE subdomain_reservation (id INTEGER PRIMARY KEY, subdomain TEXT, team_id INTEGER, team_user_id INTEGER)`).Error; err != nil {
		t.Fatalf("create reservations: %v", err)
	}
	if err := database.AutoMigrate(&models.User{}, &models.Team{}, &models.Subscription{}, &models.Plan{}, &models.UsageTeamDaily{}); err != nil {
		t.Fatalf("create teams: %v", err)
	}
	if err := database.Create(&models.Plan{ID: models.PlanSolo, Name: "Solo", MaxDataGB: 10}).Error; err != nil {
		t.Fatalf("add plan: %v", err)
	}
	if err := database.Create(&[]models.Team{{Name: "One", GivenPlan: models.PlanSolo}, {Name: "Two", GivenPlan: models.PlanSolo}}).Error; err != nil {
		t.Fatalf("add teams: %v", err)
	}
	return New(&serverdb.Db{Conn: database}), database
}

func TestGetReservedConnectionChecksClosedConnectionsAgain(t *testing.T) {
	service, database := newAccessTestService(t)
	member := serverdb.TeamUser{SecretKey: "secret", TeamID: 1}
	if err := database.Create(&member).Error; err != nil {
		t.Fatalf("create member: %v", err)
	}
	subdomain := "shop"
	closedAt := time.Now().Add(-time.Hour)
	connection := serverdb.Connection{ID: "old", Type: "http", Subdomain: &subdomain, Status: "closed", ClosedAt: &closedAt, CreatedByID: member.ID}
	if err := database.Omit("CreatedBy").Create(&connection).Error; err != nil {
		t.Fatalf("create connection: %v", err)
	}
	reserveFor := func(teamID uint, teamUserID any) {
		t.Helper()
		if err := database.Exec("DELETE FROM subdomain_reservation").Error; err != nil {
			t.Fatalf("clear reservations: %v", err)
		}
		if err := database.Exec("INSERT INTO subdomain_reservation (subdomain, team_id, team_user_id) VALUES ('Shop', ?, ?)", teamID, teamUserID).Error; err != nil {
			t.Fatalf("reserve: %v", err)
		}
	}
	check := func(name string, allowed bool) {
		t.Helper()
		if _, err := service.GetReservedConnectionById(context.Background(), "old"); (err == nil) != allowed {
			t.Errorf("%s: allowed = %v, error = %v", name, allowed, err)
		}
	}

	check("reconnect while the name is free", true)
	reserveFor(1, member.ID)
	check("own reservation", true)
	reserveFor(1, member.ID+1)
	check("a teammate's reservation", false)
	reserveFor(1, nil)
	check("a reservation without a member", false)

	service.Hosted = true
	check("the team's reservation after its member left", true)
	reserveFor(1, member.ID+1)
	check("a teammate's reservation in a shared team", true)
	reserveFor(2, nil)
	check("another team's reservation after its member left", false)
	reserveFor(1, member.ID)
	if err := database.Model(&connection).Update("closed_at", time.Now().Add(-models.ReopenWindow-time.Hour)).Error; err != nil {
		t.Fatalf("age connection: %v", err)
	}
	check("closed long ago", false)
}

func TestGetReservedConnectionRefusesRemovedOwner(t *testing.T) {
	service, database := newAccessTestService(t)
	connection := serverdb.Connection{ID: "orphan", Type: "tcp", Status: "reserved", CreatedByID: 42}
	if err := database.Omit("CreatedBy").Create(&connection).Error; err != nil {
		t.Fatalf("create connection: %v", err)
	}
	if _, err := service.GetReservedConnectionById(context.Background(), "orphan"); err == nil {
		t.Fatal("expected a connection without an owner to be refused")
	}
}

func TestTCPConnectionWorksOnce(t *testing.T) {
	service, database := newAccessTestService(t)
	member := serverdb.TeamUser{SecretKey: "secret", TeamID: 1}
	if err := database.Create(&member).Error; err != nil {
		t.Fatalf("create member: %v", err)
	}
	connection := serverdb.Connection{ID: "tcp", Type: "tcp", Status: "reserved", CreatedByID: member.ID}
	if err := database.Omit("CreatedBy").Create(&connection).Error; err != nil {
		t.Fatalf("create connection: %v", err)
	}
	ctx := context.Background()

	if _, err := service.GetReservedConnectionById(ctx, "tcp"); err != nil {
		t.Fatalf("new connection refused: %v", err)
	}
	if err := service.MarkTCPConnectionAsActive(ctx, "tcp", 30001); err != nil {
		t.Fatalf("activate: %v", err)
	}
	refused := func(state string) {
		t.Helper()
		if _, err := service.GetReservedConnectionById(ctx, "tcp"); err == nil {
			t.Errorf("%s connection accepted at login", state)
		}
		if err := service.MarkTCPConnectionAsActive(ctx, "tcp", 30002); err == nil {
			t.Errorf("%s connection got another port", state)
		}
	}
	refused("active")
	if err := service.MarkConnectionAsClosed(ctx, "tcp"); err != nil {
		t.Fatalf("close: %v", err)
	}
	refused("closed")

	// Its client may continue on it, but not for ever.
	update := func(changes map[string]any) {
		t.Helper()
		if err := database.Model(&connection).Updates(changes).Error; err != nil {
			t.Fatal(err)
		}
	}
	update(map[string]any{"reconnecting": true})
	if _, err := service.GetReservedConnectionById(ctx, "tcp"); err != nil {
		t.Fatalf("returning client refused: %v", err)
	}
	if err := service.MarkTCPConnectionAsActive(ctx, "tcp", 30003); err != nil {
		t.Fatalf("returning client got no port: %v", err)
	}
	refused("active again")
	update(map[string]any{"reconnecting": true, "status": "closed", "closed_at": time.Now().Add(-models.ReopenWindow - time.Hour)})
	if _, err := service.GetReservedConnectionById(ctx, "tcp"); err == nil {
		t.Fatal("a client came back after too long")
	}
}
