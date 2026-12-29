package server_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	serverAdmin "github.com/amalshaji/portr/internal/server/admin"
	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"gorm.io/gorm"
)

const billingSecret = "test-secret"

func newBillingServer(t *testing.T, db *gorm.DB, hosted bool, razorpay http.HandlerFunc) *serverAdmin.Server {
	t.Helper()
	api := httptest.NewServer(razorpay)
	t.Cleanup(api.Close)
	return NewTestServerWithConfig(t, db, func(cfg *serverConfig.AdminConfig) {
		cfg.Hosted = hosted
		cfg.Transport = serverConfig.TransportWebSocket
		cfg.Razorpay = serverConfig.RazorpayConfig{KeyID: "rzp_test_x", KeySecret: billingSecret, WebhookSecret: "message-secret", APIURL: api.URL}
	})
}

func signPayment(orderID, paymentID string) string {
	mac := hmac.New(sha256.New, []byte(billingSecret))
	mac.Write([]byte(orderID + "|" + paymentID))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestBilling_CreateOrderUsesTheServersPrice(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	var sent map[string]any
	srv := newBillingServer(t, db, true, func(w http.ResponseWriter, r *http.Request) {
		if id, secret, _ := r.BasicAuth(); r.URL.Path != "/v1/orders" || id != "rzp_test_x" || secret != billingSecret {
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		fmt.Fprint(w, `{"id":"order_1","amount":49900,"currency":"INR"}`)
	})
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	session := CreateSessionForUser(t, db, owner)

	status, body, resp := callJSON(t, srv, "POST", "/api/v1/billing/create-order", `{"plan":"team","amount":100}`, session, team.Slug)
	if status != http.StatusOK || body["order_id"] != "order_1" || body["key_id"] != "rzp_test_x" {
		t.Fatalf("status %d, body %v", status, body)
	}
	if sent["amount"] != float64(49900) || sent["currency"] != "INR" {
		t.Errorf("expected the server's price, sent %v", sent)
	}
	if strings.Contains(fmt.Sprint(body), billingSecret) {
		t.Error("the secret reached the browser")
	}
	if policy := resp.Header.Get("Content-Security-Policy"); !strings.Contains(policy, "https://checkout.razorpay.com") {
		t.Errorf("the page cannot open the payment window: %s", policy)
	}
	if status, _, _ := callJSON(t, srv, "POST", "/api/v1/billing/create-order", `{"plan":"free"}`, session, team.Slug); status != http.StatusBadRequest {
		t.Errorf("expected an unknown plan to be refused, got %d", status)
	}
}

func TestBilling_CreateOrderReportsRazorpayFailures(t *testing.T) {
	for answer, want := range map[int]int{
		http.StatusUnauthorized: http.StatusUnauthorized,
		http.StatusBadRequest:   http.StatusInternalServerError,
		http.StatusBadGateway:   http.StatusInternalServerError,
	} {
		t.Run(http.StatusText(answer), func(t *testing.T) {
			db, cleanup := NewTestDB(t)
			defer cleanup()
			srv := newBillingServer(t, db, true, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(answer)
			})
			owner := CreateTestUser(t, db, "owner@example.com", false)
			team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)

			if status, _, _ := callJSON(t, srv, "POST", "/api/v1/billing/create-order", `{"plan":"solo"}`, CreateSessionForUser(t, db, owner), team.Slug); status != want {
				t.Errorf("expected %d, got %d", want, status)
			}
		})
	}
}

func TestBilling_VerifyPayment(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newBillingServer(t, db, true, http.NotFound)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	session := CreateSessionForUser(t, db, owner)

	for name, tt := range map[string]struct {
		order, payment, signature string
		want                      int
	}{
		"genuine":       {"order_1", "pay_1", signPayment("order_1", "pay_1"), http.StatusOK},
		"other order":   {"order_2", "pay_1", signPayment("order_1", "pay_1"), http.StatusBadRequest},
		"not hex":       {"order_1", "pay_1", "nonsense", http.StatusBadRequest},
		"missing field": {"order_1", "pay_1", "", http.StatusBadRequest},
	} {
		body := fmt.Sprintf(`{"razorpay_order_id":%q,"razorpay_payment_id":%q,"razorpay_signature":%q}`, tt.order, tt.payment, tt.signature)
		if status, _, _ := callJSON(t, srv, "POST", "/api/v1/billing/verify-payment", body, session, team.Slug); status != tt.want {
			t.Errorf("%s: expected %d, got %d", name, tt.want, status)
		}
	}
}

func TestBilling_OnlyForOwnersOnHostedServers(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	hosted := newBillingServer(t, db, true, http.NotFound)
	selfHosted := newBillingServer(t, db, false, http.NotFound)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	admin := CreateTestUser(t, db, "admin@example.com", false)
	if err := db.Create(&models.TeamUser{TeamID: team.ID, UserID: admin.ID, Role: models.RoleAdmin}).Error; err != nil {
		t.Fatalf("create admin: %v", err)
	}

	if status, _, _ := callJSON(t, hosted, "GET", "/api/v1/billing/plans", "", CreateSessionForUser(t, db, admin), team.Slug); status != http.StatusForbidden {
		t.Errorf("expected an admin to be refused, got %d", status)
	}
	session := CreateSessionForUser(t, db, owner)
	if _, body, _ := callJSON(t, hosted, "GET", "/api/v1/billing/plans", "", session, team.Slug); body["plans"] == nil {
		t.Errorf("expected plans on a hosted server, got %v", body)
	}

	// Keys alone must not turn payments on for people running their own server.
	if status, _, _ := callJSON(t, selfHosted, "POST", "/api/v1/billing/create-order", `{"plan":"solo"}`, session, team.Slug); status != http.StatusNotFound && status != http.StatusMethodNotAllowed {
		t.Errorf("expected no billing on a self-hosted server, got %d", status)
	}
	_, config, resp := callJSON(t, selfHosted, "GET", "/api/v1/auth/auth-config", "", nil, "")
	if config["billing_enabled"] != false {
		t.Errorf("expected billing to be off, got %v", config)
	}
	if policy := resp.Header.Get("Content-Security-Policy"); strings.Contains(policy, "razorpay") {
		t.Errorf("a self-hosted server allows Razorpay: %s", policy)
	}
}

func TestBilling_PaymentMessages(t *testing.T) {
	const path = "/api/v1/razorpay/webhook"
	body := `{"event":"subscription.charged","created_at":100,"payload":{
		"subscription":{"entity":{"id":"sub_1","status":"active","current_start":100,"current_end":1000,"notes":{"team_id":"7","plan":"solo"}}},
		"payment":{"entity":{"id":"pay_1","status":"captured","amount":9900,"currency":"INR"}}}}`
	mac := hmac.New(sha256.New, []byte("message-secret"))
	mac.Write([]byte(body))
	send := func(srv *serverAdmin.Server, signature string) *http.Response {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Razorpay-Signature", signature)
		resp := DoRequest(t, srv, req)
		resp.Body.Close()
		return resp
	}

	db, cleanup := NewTestDB(t)
	defer cleanup()
	unused := func(http.ResponseWriter, *http.Request) {}
	srv := newBillingServer(t, db, true, unused)
	if resp := send(srv, strings.Repeat("0", 64)); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a fake message got %d", resp.StatusCode)
	}
	for range 2 {
		if resp := send(srv, hex.EncodeToString(mac.Sum(nil))); resp.StatusCode != http.StatusNoContent {
			t.Errorf("a real message got %d", resp.StatusCode)
		}
	}
	var invoices int64
	db.Model(&models.Invoice{}).Where("team_id = 7 AND amount = 9900").Count(&invoices)
	if invoices != 1 {
		t.Errorf("%d invoices, want 1", invoices)
	}

	// Self-hosted servers have no such address.
	if resp := send(newBillingServer(t, db, false, unused), hex.EncodeToString(mac.Sum(nil))); resp.StatusCode < 400 {
		t.Errorf("a self-hosted server answered %d", resp.StatusCode)
	}

	// Razorpay sends it again when the database is down.
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.Close()
	}
	if resp := send(srv, hex.EncodeToString(mac.Sum(nil))); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("without a database it got %d", resp.StatusCode)
	}
}
