package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/config"
	serverdb "github.com/amalshaji/portr/internal/server/db"
	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

// newMigratedTestDB returns a database with the real tables and indexes: a new
// SQLite file, or the empty PostgreSQL database in PORTR_TEST_POSTGRES_URL.
func newMigratedTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	cfg := &config.DatabaseConfig{Driver: "sqlite", Url: "sqlite://" + filepath.Join(t.TempDir(), "portr.sqlite")}
	dialect, migrations := goose.DialectSQLite3, "sqlite"
	if url := os.Getenv("PORTR_TEST_POSTGRES_URL"); url != "" {
		cfg = &config.DatabaseConfig{Driver: "postgres", Url: url}
		dialect, migrations = goose.DialectPostgres, "postgres"
	}
	database := serverdb.New(cfg)
	database.Connect()
	conn, err := database.Conn.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	migrate(t, conn, dialect, migrations)
	return database.Conn
}

func migrate(t *testing.T, conn *sql.DB, dialect goose.Dialect, migrations string) {
	t.Helper()
	provider, err := goose.NewProvider(dialect, conn, os.DirFS(filepath.Join("../../../../migrations", migrations)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Up(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// atOnce runs the calls together and returns their errors in order.
func atOnce(calls ...func() error) []error {
	errs := make([]error, len(calls))
	start := make(chan struct{})
	var jobs sync.WaitGroup
	for i, call := range calls {
		jobs.Go(func() {
			<-start
			errs[i] = call()
		})
	}
	close(start)
	jobs.Wait()
	return errs
}

func TestManySubdomainsCanBeClaimedAtOnce(t *testing.T) {
	db := newMigratedTestDB(t)
	team := createInviteTeam(t, db, t.Name())
	person := createInviteActor(t, db, team, "many@example.com", false, models.RoleMember)
	connections := NewConnectionService(db, false, "")
	reservations := NewSubdomainService(db, false)

	for round := range 10 {
		var calls []func() error
		for i := range 40 {
			name := fmt.Sprintf("many%dx%d", round, i)
			calls = append(calls, func() error {
				if i%4 == 0 {
					_, err := reservations.Reserve(context.Background(), person, name, 1000)
					return err
				}
				_, err := connections.Create(context.Background(), person, models.ConnectionTypeHTTP, &name, "")
				return err
			})
		}
		for i, err := range atOnce(calls...) {
			if err != nil {
				t.Errorf("round %d, claim %d: %v", round, i, err)
			}
		}
	}
}

func TestSubdomainClaimedAtOnceHasOneWinner(t *testing.T) {
	db := newMigratedTestDB(t)
	team := createInviteTeam(t, db, t.Name())
	var people []*models.TeamUser
	for i := range 6 {
		people = append(people, createInviteActor(t, db, team, fmt.Sprintf("one%d@example.com", i), false, models.RoleMember))
	}
	connections := NewConnectionService(db, false, "")
	reservations := NewSubdomainService(db, false)

	for round := range 30 {
		name := fmt.Sprintf("one%d", round)
		var calls []func() error
		for i, person := range people {
			calls = append(calls, func() error {
				if i%2 == 0 {
					_, err := reservations.Reserve(context.Background(), person, name, 1000)
					return err
				}
				_, err := connections.Create(context.Background(), person, models.ConnectionTypeHTTP, &name, "")
				return err
			})
		}
		winners := 0
		for i, err := range atOnce(calls...) {
			switch {
			case err == nil:
				winners++
			case !errors.Is(err, ErrSubdomainUnavailable) && !errors.Is(err, ErrSubdomainReserved) && !errors.Is(err, ErrSubdomainInUse):
				t.Errorf("round %d, claim %d: %v", round, i, err)
			}
		}
		if winners != 1 {
			t.Errorf("round %d: %d people got the subdomain", round, winners)
		}
	}
}

func TestReservationsAtOnceStayWithinTheLimit(t *testing.T) {
	db := newMigratedTestDB(t)
	const limit = 3
	for _, hosted := range []bool{false, true} {
		team := createInviteTeam(t, db, fmt.Sprintf("%s hosted %t", t.Name(), hosted))
		one := createInviteActor(t, db, team, fmt.Sprintf("limit1%t@example.com", hosted), false, models.RoleMember)
		two := createInviteActor(t, db, team, fmt.Sprintf("limit2%t@example.com", hosted), false, models.RoleMember)
		service := NewSubdomainService(db, hosted)

		var calls []func() error
		for i := range 20 {
			person := one
			if hosted && i%2 == 0 {
				person = two // the team shares one limit
			}
			calls = append(calls, func() error {
				_, err := service.Reserve(context.Background(), person, fmt.Sprintf("limit%t%d", hosted, i), limit)
				return err
			})
		}
		reserved := 0
		for i, err := range atOnce(calls...) {
			var over *ReservationLimitError
			switch {
			case err == nil:
				reserved++
			case !errors.As(err, &over):
				t.Errorf("hosted %t, reservation %d: %v", hosted, i, err)
			}
		}
		if reserved != limit {
			t.Errorf("hosted %t: %d names reserved, the limit is %d", hosted, reserved, limit)
		}
	}
}
