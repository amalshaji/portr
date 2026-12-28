package scheduler

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestClearOldConnections(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Connection{}); err != nil {
		t.Fatal(err)
	}
	daysAgo := func(days int) *time.Time {
		at := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
		return &at
	}
	connections := []models.Connection{
		{ID: "recent", Status: models.ConnectionStatusClosed, ClosedAt: daysAgo(89)},
		{ID: "active", Status: models.ConnectionStatusActive, StartedAt: daysAgo(200)},
		{ID: "reopened", Status: models.ConnectionStatusActive, ClosedAt: daysAgo(100)},
	}
	for i := range 2*connectionsPerDelete + 1 {
		connections = append(connections, models.Connection{ID: fmt.Sprintf("old-%d", i), Status: models.ConnectionStatusClosed, ClosedAt: daysAgo(91)})
	}
	if err := db.Omit("CreatedBy", "Team").CreateInBatches(&connections, 200).Error; err != nil {
		t.Fatal(err)
	}

	if err := New(db, true).clearOldConnections(); err != nil {
		t.Fatal(err)
	}
	var left []string
	db.Model(&models.Connection{}).Order("id").Pluck("id", &left)
	if want := []string{"active", "recent", "reopened"}; !slices.Equal(left, want) {
		t.Fatalf("left %v, want %v", left, want)
	}
}

func TestOnlyHostedServersClearOldConnections(t *testing.T) {
	for _, hosted := range []bool{true, false} {
		clears := slices.ContainsFunc(New(nil, hosted).jobs, func(job Job) bool { return job.Name == "Clear old connections" })
		if clears != hosted {
			t.Errorf("hosted = %v: clears old connections = %v", hosted, clears)
		}
	}
}
