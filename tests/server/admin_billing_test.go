package server_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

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

func signPayment(subscriptionID, paymentID string) string {
	mac := hmac.New(sha256.New, []byte(billingSecret))
	mac.Write([]byte(paymentID + "|" + subscriptionID))
	return hex.EncodeToString(mac.Sum(nil))
}

// fakeRazorpay keeps plans and subscriptions like Razorpay's API does.
type fakeRazorpay struct {
	mu            sync.Mutex
	plans         []map[string]any
	subscriptions map[string]map[string]any
	created       int
	refunds       []string
	// down makes every request fail.
	down bool
	// onRefund runs while a refund is under way.
	onRefund func()
}

func (f *fakeRazorpay) setStatus(id, status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subscriptions[id]["status"] = status
}

func (f *fakeRazorpay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	if id, secret, _ := r.BasicAuth(); id != "rzp_test_x" || secret != billingSecret {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var input map[string]any
	_ = json.NewDecoder(r.Body).Decode(&input)
	id, action, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v1/subscriptions/"), "/")
	var answer any
	switch {
	case r.URL.Path == "/v1/plans" && r.Method == "GET":
		answer = map[string]any{"items": f.plans}
	case r.URL.Path == "/v1/plans":
		input["id"] = fmt.Sprintf("plan_%d", len(f.plans)+1)
		f.plans = append(f.plans, input)
		answer = input
	case r.URL.Path == "/v1/subscriptions":
		f.created++
		input["id"], input["status"], input["created_at"] = fmt.Sprintf("sub_%d", f.created), "created", 100
		f.subscriptions[input["id"].(string)] = input
		answer = input
	case strings.HasSuffix(r.URL.Path, "/refund"):
		f.refunds = append(f.refunds, r.URL.Path+" "+r.Header.Get("X-Refund-Idempotency"))
		if hook := f.onRefund; hook != nil {
			f.onRefund = nil
			f.mu.Unlock()
			hook()
			f.mu.Lock()
		}
		answer = map[string]any{"id": "rfnd_1", "status": "processed"}
	case f.subscriptions[id] == nil:
		w.WriteHeader(http.StatusBadRequest)
		answer = map[string]any{"error": map[string]any{"description": "The ID provided is invalid or could not be found."}}
	default:
		if action == "cancel" {
			f.subscriptions[id]["status"] = "cancelled"
		}
		answer = f.subscriptions[id]
	}
	_ = json.NewEncoder(w).Encode(answer)
}

func newFakeRazorpay() *fakeRazorpay {
	return &fakeRazorpay{subscriptions: map[string]map[string]any{}}
}

func TestBilling_SubscribeUsesTheServersPrice(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	razorpay := newFakeRazorpay()
	// Same plan at an old price, which must not be used.
	razorpay.plans = []map[string]any{{
		"id": "plan_1", "period": "monthly", "interval": 1,
		"item":  map[string]any{"name": "Portr Team", "amount": 100, "currency": "INR"},
		"notes": map[string]any{"portr_plan": "team"},
	}, {"id": "plan_2", "period": "monthly", "interval": 1, "item": map[string]any{}, "notes": []any{}}}
	srv := newBillingServer(t, db, true, razorpay.ServeHTTP)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	session := CreateSessionForUser(t, db, owner)

	status, body, resp := callJSON(t, srv, "POST", "/api/v1/billing/subscribe", `{"plan":"team","amount":100}`, session, team.Slug)
	if status != http.StatusOK || body["subscription_id"] != "sub_1" || body["key_id"] != "rzp_test_x" {
		t.Fatalf("status %d, body %v", status, body)
	}
	sent := razorpay.subscriptions["sub_1"]
	if sent["plan_id"] != "plan_3" || fmt.Sprint(sent["notes"]) != fmt.Sprintf("map[plan:team team_id:%d]", team.ID) {
		t.Errorf("unexpected subscription %v", sent)
	}
	if item := razorpay.plans[2]["item"].(map[string]any); item["amount"] != float64(49900) || item["currency"] != "INR" {
		t.Errorf("expected the server's price, sent %v", item)
	}
	if strings.Contains(fmt.Sprint(body), billingSecret) {
		t.Error("the secret reached the browser")
	}
	if policy := resp.Header.Get("Content-Security-Policy"); !strings.Contains(policy, "https://checkout.razorpay.com") {
		t.Errorf("the page cannot open the payment window: %s", policy)
	}

	// A new price counts at once, also for a window that was already opened.
	db.Model(&models.Plan{}).Where("id = ?", "team").Update("monthly_price", 59900)
	if _, body, _ := callJSON(t, srv, "POST", "/api/v1/billing/subscribe", `{"plan":"team"}`, session, team.Slug); body["subscription_id"] != "sub_2" {
		t.Errorf("after a price change got %v", body)
	}
	if item := razorpay.plans[3]["item"].(map[string]any); item["amount"] != float64(59900) || razorpay.subscriptions["sub_2"]["plan_id"] != "plan_4" || razorpay.subscriptions["sub_1"]["status"] != "cancelled" {
		t.Errorf("the old price is still in use: %v", razorpay.subscriptions)
	}
	if status, _, _ := callJSON(t, srv, "POST", "/api/v1/billing/subscribe", `{"plan":"free"}`, session, team.Slug); status != http.StatusBadRequest {
		t.Errorf("expected an unknown plan to be refused, got %d", status)
	}
}

func TestBilling_NobodyCanPayTwice(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	razorpay := newFakeRazorpay()
	srv := newBillingServer(t, db, true, razorpay.ServeHTTP)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	session := CreateSessionForUser(t, db, owner)
	subscribe := func(plan string) (int, any) {
		t.Helper()
		status, body, _ := callJSON(t, srv, "POST", "/api/v1/billing/subscribe", fmt.Sprintf(`{"plan":%q}`, plan), session, team.Slug)
		return status, body["subscription_id"]
	}

	// Several tabs share one subscription.
	var tabs sync.WaitGroup
	for range 3 {
		tabs.Go(func() {
			if status, id := subscribe("team"); status != http.StatusOK || id != "sub_1" {
				t.Errorf("another tab got %d, %v", status, id)
			}
		})
	}
	tabs.Wait()

	// Choosing the other plan makes the first window unusable.
	if status, id := subscribe("solo"); status != http.StatusOK || id != "sub_2" {
		t.Errorf("the other plan got %d, %v", status, id)
	}
	if got := razorpay.subscriptions["sub_1"]["status"]; got != "cancelled" {
		t.Errorf("the unpaid subscription is %v", got)
	}

	// Paid at Razorpay, but its message has not arrived.
	razorpay.setStatus("sub_2", "active")
	for _, plan := range []string{"solo", "team"} {
		if status, _ := subscribe(plan); status != http.StatusConflict {
			t.Errorf("paying again for %s got %d", plan, status)
		}
	}

	// It ended, so the team can start over, unless the period is still paid.
	razorpay.setStatus("sub_2", "expired")
	if status, id := subscribe("team"); status != http.StatusOK || id != "sub_3" {
		t.Errorf("after it ended got %d, %v", status, id)
	}

	// A renewal failed, so the team can pay with a new subscription. The old one
	// stays until then, because Razorpay may still collect it.
	for i, failed := range []string{"pending", "halted"} {
		razorpay.setStatus("sub_3", failed)
		if status, id := subscribe("team"); status != http.StatusOK || id != "sub_4" || razorpay.subscriptions["sub_3"]["status"] != failed {
			t.Errorf("%d: after a failed renewal got %d, %v", i, status, id)
		}
	}

	db.Model(&models.Subscription{}).Where("razorpay_id = ?", "sub_2").Update("paid_until", time.Now().Add(time.Hour).UTC())
	if _, body, _ := callJSON(t, srv, "GET", "/api/v1/billing/plans", "", session, team.Slug); body["current_plan"] != "solo" {
		t.Errorf("expected Solo as the current plan, got %v", body["current_plan"])
	}
}

func TestBilling_CurrentPlan(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newBillingServer(t, db, true, http.NotFound)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	session := CreateSessionForUser(t, db, owner)
	expect := func(when, current, given string) {
		t.Helper()
		if _, body, _ := callJSON(t, srv, "GET", "/api/v1/billing/plans", "", session, team.Slug); body["current_plan"] != current || body["given_plan"] != given {
			t.Errorf("%s: got current %v and given %v", when, body["current_plan"], body["given_plan"])
		}
	}

	expect("a new team", "", "")
	db.Model(&models.Team{}).Where("id = ?", team.ID).Update("given_plan", "team")
	expect("with a plan from staff", "", "team")
	yesterday := time.Now().Add(-24 * time.Hour).UTC()
	subscription := models.Subscription{TeamID: team.ID, RazorpayID: "sub_1", Plan: "solo", Status: "pending", StatusAt: yesterday, PaidUntil: &yesterday}
	if err := db.Create(&subscription).Error; err != nil {
		t.Fatal(err)
	}
	db.Model(&models.Team{}).Where("id = ?", team.ID).Update("given_plan", "")
	expect("while a renewal is late", "solo", "")
	db.Model(&subscription).Update("status", "cancelled")
	expect("after it ended", "", "")
}

func TestBilling_SoloIsForOnePerson(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newBillingServer(t, db, true, newFakeRazorpay().ServeHTTP)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	session := CreateSessionForUser(t, db, owner)
	member := CreateTestUser(t, db, "member@example.com", false)
	invite := models.TeamInvite{TeamID: team.ID, Email: "new@example.com", Role: models.RoleMember, TokenHash: "x", ExpiresAt: time.Now().Add(time.Hour).UTC()}
	if err := errors.Join(db.Create(&models.TeamUser{TeamID: team.ID, UserID: member.ID, Role: models.RoleMember}).Error, db.Create(&invite).Error); err != nil {
		t.Fatal(err)
	}

	status, body, _ := callJSON(t, srv, "POST", "/api/v1/billing/subscribe", `{"plan":"solo"}`, session, team.Slug)
	if status != http.StatusConflict || body["error"] != "To choose Solo, first remove 2 people and invites." {
		t.Errorf("got %d, %v", status, body)
	}
	if status, _, _ := callJSON(t, srv, "POST", "/api/v1/billing/subscribe", `{"plan":"team"}`, session, team.Slug); status != http.StatusOK {
		t.Errorf("Team got %d", status)
	}
}

func TestBilling_SubscribeReportsRazorpayFailures(t *testing.T) {
	for _, answer := range []int{http.StatusUnauthorized, http.StatusBadRequest, http.StatusBadGateway} {
		db, cleanup := NewTestDB(t)
		srv := newBillingServer(t, db, true, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(answer) })
		owner := CreateTestUser(t, db, "owner@example.com", false)
		team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
		if status, body, _ := callJSON(t, srv, "POST", "/api/v1/billing/subscribe", `{"plan":"solo"}`, CreateSessionForUser(t, db, owner), team.Slug); status != http.StatusInternalServerError || body["error"] == nil {
			t.Errorf("after %d from Razorpay got %d, %v", answer, status, body)
		}
		cleanup()
	}
}

func TestBilling_VerifyPayment(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := newBillingServer(t, db, true, http.NotFound)
	owner := CreateTestUser(t, db, "owner@example.com", false)
	team, _ := CreateTeamAndTeamUser(t, db, "Acme", owner, models.RoleOwner)
	session := CreateSessionForUser(t, db, owner)
	for id, teamID := range map[string]uint{"sub_1": team.ID, "sub_2": team.ID, "sub_other": team.ID + 1} {
		if err := db.Create(&models.Subscription{TeamID: teamID, RazorpayID: id, Plan: "solo", Status: "created", StatusAt: time.Now()}).Error; err != nil {
			t.Fatal(err)
		}
	}

	for name, tt := range map[string]struct {
		subscription, signature string
		want                    int
	}{
		"genuine":            {"sub_1", signPayment("sub_1", "pay_1"), http.StatusOK},
		"other subscription": {"sub_2", signPayment("sub_1", "pay_1"), http.StatusBadRequest},
		"other team":         {"sub_other", signPayment("sub_other", "pay_1"), http.StatusBadRequest},
		"not hex":            {"sub_1", "nonsense", http.StatusBadRequest},
		"missing field":      {"sub_1", "", http.StatusBadRequest},
	} {
		body := fmt.Sprintf(`{"razorpay_subscription_id":%q,"razorpay_payment_id":"pay_1","razorpay_signature":%q}`, tt.subscription, tt.signature)
		if status, _, _ := callJSON(t, srv, "POST", "/api/v1/billing/verify-payment", body, session, team.Slug); status != tt.want {
			t.Errorf("%s: expected %d, got %d", name, tt.want, status)
		}
	}
	// The browser's word alone never turns a plan on.
	if _, body, _ := callJSON(t, srv, "GET", "/api/v1/billing/plans", "", session, team.Slug); body["current_plan"] != "" {
		t.Errorf("expected no plan, got %v", body["current_plan"])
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
	if _, body, _ := callJSON(t, hosted, "GET", "/api/v1/billing/plans", "", session, team.Slug); body["plans"] == nil || body["test_mode"] != true {
		t.Errorf("expected plans on a hosted server, got %v", body)
	}

	// Keys alone must not turn payments on for people running their own server.
	if status, _, _ := callJSON(t, selfHosted, "POST", "/api/v1/billing/subscribe", `{"plan":"solo"}`, session, team.Slug); status != http.StatusNotFound && status != http.StatusMethodNotAllowed {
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
