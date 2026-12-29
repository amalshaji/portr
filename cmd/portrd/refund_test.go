package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestRefundAsksFirst(t *testing.T) {
	database, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "refund.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&models.Team{}, &models.Subscription{}, &models.Invoice{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	until := now.AddDate(0, 1, 0)
	team := models.Team{Name: "Acme"}
	if err := database.Create(&team).Error; err != nil {
		t.Fatal(err)
	}
	subscription := models.Subscription{TeamID: team.ID, RazorpayID: "sub_1", Plan: "team", Status: "active", PaidUntil: &until}
	if err := database.Create(&subscription).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&models.Invoice{TeamID: team.ID, SubscriptionID: subscription.ID, RazorpayPaymentID: "pay_1",
		Plan: "team", Amount: 49900, Currency: "INR", PaidAt: now}).Error; err != nil {
		t.Fatal(err)
	}

	var sent []string
	down := false
	razorpay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		status := "active"
		if r.Method == http.MethodPost {
			sent = append(sent, r.URL.Path)
			status = "cancelled"
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"x_1","status":%q}`, status)
	}))
	defer razorpay.Close()
	subscriptions := services.NewSubscriptionService(database, services.NewRazorpayService(razorpay.URL, "rzp_test_x", "secret"))
	run := func(payment, answer string) (string, error) {
		var out bytes.Buffer
		err := refund(context.Background(), subscriptions, payment, strings.NewReader(answer), &out)
		return out.String(), err
	}

	if _, err := run("pay_2", "yes\n"); err == nil {
		t.Fatal("an unknown payment was refunded")
	}
	for _, answer := range []string{"", "\n", "no\n", "y\n"} {
		out, err := run("pay_1", answer)
		if err == nil || len(sent) != 0 {
			t.Fatalf("answer %q: error %v, sent %v", answer, err, sent)
		}
		for _, want := range []string{"Acme (acme)", "pay_1", "499.00 INR", "pays for ends now", "cannot be undone"} {
			if !strings.Contains(out, want) {
				t.Fatalf("%q is missing in\n%s", want, out)
			}
		}
	}
	down = true
	if _, err := run("pay_1", "yes\n"); err == nil {
		t.Fatal("Razorpay was down, but the command said nothing")
	}
	down = false
	if _, err := run("pay_1", "yes\n"); err != nil || strings.Join(sent, " ") != "/v1/subscriptions/sub_1/cancel /v1/payments/pay_1/refund" {
		t.Fatalf("error %v, sent %v", err, sent)
	}
	if out, err := run("pay_1", "yes\n"); err != nil || !strings.Contains(out, "already refunded") || len(sent) != 2 {
		t.Fatalf("again: error %v, sent %v\n%s", err, sent, out)
	}
	// A deleted team can still be found.
	if err := database.Delete(&team).Error; err != nil {
		t.Fatal(err)
	}
	if out, err := run("pay_1", ""); err != nil || !strings.Contains(out, "acme") {
		t.Fatalf("deleted team: %v\n%s", err, out)
	}
}
