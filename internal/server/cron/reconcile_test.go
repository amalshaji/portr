package cron

import (
	"context"
	"slices"
	"testing"

	serverdb "github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/server/service"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type recordingReconciler struct{ ids []string }

func (r *recordingReconciler) ReconcileConnection(id string) { r.ids = append(r.ids, id) }

func TestReconcileChecksEveryActiveConnection(t *testing.T) {
	database, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&serverdb.Connection{}); err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&[]serverdb.Connection{
		{ID: "http", Type: "http", Status: "active"},
		{ID: "tcp", Type: "tcp", Status: "active"},
		{ID: "reserved", Type: "http", Status: "reserved"},
		{ID: "closed", Type: "http", Status: "closed"},
	}).Error; err != nil {
		t.Fatal(err)
	}

	reconciler := &recordingReconciler{}
	New(service.New(&serverdb.Db{Conn: database}), reconciler).reconcileActiveConnections(context.Background())
	slices.Sort(reconciler.ids)
	if !slices.Equal(reconciler.ids, []string{"http", "tcp"}) {
		t.Fatalf("unexpected reconciled connections: %v", reconciler.ids)
	}
}
