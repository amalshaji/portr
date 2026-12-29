package main

import (
	"testing"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestMakeSuperuser(t *testing.T) {
	database, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&models.User{}); err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{"staff@example.com", "customer@example.com"} {
		if err := database.Create(&models.User{Email: email}).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := makeSuperuser(database, " Staff@Example.com "); err != nil {
		t.Fatal(err)
	}
	var superusers []string
	database.Model(&models.User{}).Where("is_superuser = ?", true).Pluck("email", &superusers)
	if len(superusers) != 1 || superusers[0] != "staff@example.com" {
		t.Fatalf("unexpected superusers: %v", superusers)
	}
	if err := makeSuperuser(database, "nobody@example.com"); err == nil {
		t.Fatal("expected an unknown address to be refused")
	}
}
