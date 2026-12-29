package db

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/config"
	"gorm.io/gorm"
)

// The race detector fails this test if Connect leaves a table to be prepared
// on first use.
func TestTablesCanBeUsedAtOnceAfterConnecting(t *testing.T) {
	database := New(&config.DatabaseConfig{Driver: "sqlite", Url: filepath.Join(t.TempDir(), "start.sqlite")})
	database.Connect()
	var jobs sync.WaitGroup
	start := make(chan struct{})
	for _, model := range append(models.All(), &Connection{}, &TeamUser{}) {
		for range 4 {
			jobs.Go(func() {
				<-start
				_ = database.Conn.Session(&gorm.Session{DryRun: true}).Limit(1).Find(model)
			})
		}
	}
	close(start)
	jobs.Wait()
}

func TestOpenPostgresLimitsConnections(t *testing.T) {
	// Opening is lazy, so no database is needed.
	conn, err := openPostgres("postgres://user:pass@localhost:5432/portr", 7)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	defer func() { _ = conn.Close() }()

	if got := conn.Stats().MaxOpenConnections; got != 7 {
		t.Fatalf("expected at most 7 open connections, got %d", got)
	}
}

func TestSQLiteTransactionsWaitForEachOther(t *testing.T) {
	database := New(&config.DatabaseConfig{Driver: "sqlite", Url: "sqlite://" + filepath.Join(t.TempDir(), "portr.sqlite")})
	database.Connect()
	if err := database.Conn.Exec("CREATE TABLE counter (value INTEGER); INSERT INTO counter VALUES (0)").Error; err != nil {
		t.Fatal(err)
	}

	addOne := func() error {
		return database.Conn.Transaction(func(tx *gorm.DB) error {
			var value int
			if err := tx.Raw("SELECT value FROM counter").Scan(&value).Error; err != nil {
				return err
			}
			time.Sleep(20 * time.Millisecond)
			return tx.Exec("UPDATE counter SET value = ?", value+1).Error
		})
	}
	const writers = 10
	results := make(chan error, writers)
	for range writers {
		go func() { results <- addOne() }()
	}
	for range writers {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}

	var value int
	if err := database.Conn.Raw("SELECT value FROM counter").Scan(&value).Error; err != nil {
		t.Fatal(err)
	}
	if value != writers {
		t.Errorf("got %d, want %d", value, writers)
	}
}
