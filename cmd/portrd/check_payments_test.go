package main

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestCheckPaymentsCountsMissingMessages(t *testing.T) {
	database, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "payments.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&models.Subscription{}); err != nil {
		t.Fatal(err)
	}
	output := func() string {
		var out bytes.Buffer
		if err := checkPayments(context.Background(), database, &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	add := func(id, status string, paidUntil *time.Time) {
		row := models.Subscription{TeamID: 1, RazorpayID: id, Plan: models.PlanSolo, Status: status, StatusAt: time.Now().UTC(), PaidUntil: paidUntil}
		if err := database.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	ago := func(d time.Duration) *time.Time {
		at := time.Now().UTC().Add(-d)
		return &at
	}

	add("sub_new", "created", nil)
	add("sub_approved", "authenticated", nil)
	add("sub_paid", "active", ago(-time.Hour))
	add("sub_renewing", "active", ago(47*time.Hour))
	for _, status := range []string{"pending", "halted", "paused", "cancelled", "completed", "expired"} {
		add("sub_"+status, status, ago(90*24*time.Hour))
	}
	if got := output(); got != "" {
		t.Fatalf("nothing is wrong, got %q", got)
	}

	add("sub_renewal_missing", "active", ago(49*time.Hour))
	add("sub_first_missing", "authenticated", ago(49*time.Hour))
	if got, want := output(), "2x no message from Razorpay about a payment that was due\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
