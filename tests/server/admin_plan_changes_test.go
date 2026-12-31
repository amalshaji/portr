package server_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	serverAdmin "github.com/amalshaji/portr/internal/server/admin"
	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/admin/services"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"gorm.io/gorm"
)

const month = 30 * 24 * time.Hour

type planTest struct {
	t        *testing.T
	db       *gorm.DB
	srv      *serverAdmin.Server
	razorpay *fakeRazorpay
	jobs     *services.SubscriptionService
	team     *models.Team
	owner    *models.TeamUser
	session  *models.Session
	staff    *models.Session
	sent     int64
}

func newPlanTest(t *testing.T) *planTest {
	t.Helper()
	db, cleanup := NewTestDB(t)
	t.Cleanup(cleanup)
	p := &planTest{t: t, db: db, razorpay: newFakeRazorpay(), sent: time.Now().Add(-time.Hour).Unix()}
	api := httptest.NewServer(p.razorpay)
	t.Cleanup(api.Close)
	p.srv = newBillingServer(t, db, true, p.razorpay.ServeHTTP)
	p.jobs = services.NewSubscriptionService(db, services.NewRazorpayService(api.URL, "rzp_test_x", billingSecret))
	user := CreateTestUser(t, db, "owner@example.com", false)
	p.team, p.owner = CreateTeamAndTeamUser(t, db, "Acme", user, models.RoleOwner)
	p.session = CreateSessionForUser(t, db, user)
	p.staff = CreateSessionForUser(t, db, CreateTestUser(t, db, "staff@example.com", true))
	return p
}

func (p *planTest) call(method, path, body string, want int) map[string]any {
	p.t.Helper()
	status, response, _ := callJSON(p.t, p.srv, method, "/api/v1/"+path, body, p.session, p.team.Slug)
	if status != want {
		p.t.Fatalf("%s %s %s: %d %v, want %d", method, path, body, status, response, want)
	}
	return response
}

// subscribe opens the payment window and returns the subscription and when it
// is charged first.
func (p *planTest) subscribe(plan string) (string, time.Time) {
	p.t.Helper()
	body := p.call("POST", "billing/subscribe", fmt.Sprintf(`{"plan":%q}`, plan), http.StatusOK)
	id := body["subscription_id"].(string)
	startsAt, _ := body["starts_at"].(string)
	at, _ := time.Parse(time.RFC3339, startsAt)
	asked, _ := p.razorpay.subscriptions[id]["start_at"].(float64)
	if startsAt == "" && asked != 0 || startsAt != "" && int64(asked) != at.Unix() {
		p.t.Fatalf("told the owner %q but Razorpay %v", startsAt, asked)
	}
	return id, at
}

// message sends what Razorpay would. With an end, a payment was taken for the
// month before it.
func (p *planTest) message(id, status string, end time.Time) {
	p.t.Helper()
	p.razorpay.setStatus(id, status)
	p.sent++
	notes := p.razorpay.subscriptions[id]["notes"].(map[string]any)
	event, payment := "subscription."+status, ""
	if !end.IsZero() {
		event = "subscription.charged"
		amount := map[any]int{"solo": 9900, "team": 49900}[notes["plan"]]
		payment = fmt.Sprintf(`,"payment":{"entity":{"id":"pay_%s_%d","status":"captured","amount":%d,"currency":"INR"}}`, id, end.Unix(), amount)
	}
	p.post(fmt.Sprintf(`{"event":%q,"created_at":%d,"payload":{"subscription":{"entity":{"id":%q,"status":%q,"current_start":%d,"current_end":%d,
		"notes":{"team_id":%q,"plan":%q}}}%s}}`, event, p.sent, id, status, end.Add(-month).Unix(), end.Unix(), notes["team_id"], notes["plan"], payment))
}

func (p *planTest) post(body string) {
	p.t.Helper()
	mac := hmac.New(sha256.New, []byte("message-secret"))
	mac.Write([]byte(body))
	req := httptest.NewRequest("POST", "/api/v1/razorpay/webhook", strings.NewReader(body))
	req.Header.Set("X-Razorpay-Signature", hex.EncodeToString(mac.Sum(nil)))
	resp := DoRequest(p.t, p.srv, req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		p.t.Fatalf("the message got %d", resp.StatusCode)
	}
}

func (p *planTest) paidUntil(id string) time.Time {
	p.t.Helper()
	var row models.Subscription
	if err := p.db.Where("razorpay_id = ?", id).First(&row).Error; err != nil {
		p.t.Fatal(err)
	}
	if row.PaidUntil == nil {
		return time.Time{}
	}
	return *row.PaidUntil
}

// expect compares the plan that tunnels get and the subscriptions that Razorpay
// can still charge.
func (p *planTest) expect(when, plan string, charging ...string) teamrules.Rules {
	p.t.Helper()
	rules, err := teamrules.LoadOne(context.Background(), p.db, p.team.ID)
	if err != nil || rules.Plan != plan {
		p.t.Fatalf("%s: plan %q, error %v, want %q", when, rules.Plan, err, plan)
	}
	var open []string
	for id, subscription := range p.razorpay.subscriptions {
		if !slices.Contains([]any{"cancelled", "expired", "completed"}, subscription["status"]) {
			open = append(open, id)
		}
	}
	slices.Sort(open)
	if !slices.Equal(open, charging) {
		p.t.Fatalf("%s: Razorpay can charge %v, want %v", when, open, charging)
	}
	return rules
}

func near(a, b time.Time) bool { return a.Sub(b).Abs() < 2*time.Minute }

func TestPlanChange_UpgradeUsesTheUnusedMoney(t *testing.T) {
	p := newPlanTest(t)
	solo, _ := p.subscribe("solo")
	end := time.Now().Add(20 * 24 * time.Hour)
	p.message(solo, "active", end)
	p.expect("on Solo", "solo", solo)

	// 20 of 30 days for 99 are worth 66, which pays 3.97 days of Team.
	team, startsAt := p.subscribe("team")
	credit := month * 99 * 20 / 30 / 499
	if !near(startsAt, time.Now().Add(credit)) {
		t.Fatalf("Team is charged at %v, want in %v", startsAt, credit)
	}
	p.expect("before the owner approves", "solo", solo, team)
	if again, _ := p.subscribe("team"); again != team {
		t.Fatalf("another tab got %s", again)
	}

	p.message(team, "authenticated", time.Time{})
	rules := p.expect("after approving", "team", team)
	if !near(*rules.PlanUntil, startsAt) || p.paidUntil(solo).After(time.Now()) {
		t.Fatalf("Team until %v, Solo until %v", rules.PlanUntil, p.paidUntil(solo))
	}
	p.call("POST", "billing/subscribe", `{"plan":"team"}`, http.StatusConflict)

	p.message(team, "active", startsAt.Add(month))
	if rules := p.expect("after the first charge", "team", team); !near(*rules.PlanUntil, startsAt.Add(month)) {
		t.Fatalf("Team until %v", rules.PlanUntil)
	}
}

func TestPlanChange_MoneyIsNotUsedTwice(t *testing.T) {
	p := newPlanTest(t)
	solo, _ := p.subscribe("solo")
	end := time.Now().Add(20 * 24 * time.Hour)
	p.message(solo, "active", end)
	charged := p.sent
	team, startsAt := p.subscribe("team")
	p.message(team, "authenticated", time.Time{})
	p.call("POST", "billing/cancel", "", http.StatusOK)
	if rules := p.expect("cancelled during the free days", "team"); !near(*rules.PlanUntil, startsAt) {
		t.Fatalf("Team until %v", rules.PlanUntil)
	}

	// Razorpay repeats an old message.
	p.sent = charged - 1
	p.razorpay.subscriptions[solo]["status"] = "active"
	p.message(solo, "active", end)
	p.razorpay.subscriptions[solo]["status"] = "cancelled"
	if p.paidUntil(solo).After(time.Now()) {
		t.Fatal("the Solo time came back")
	}
	p.db.Model(&models.Subscription{}).Where("razorpay_id = ?", team).Update("paid_until", time.Now().Add(-time.Hour).UTC())
	p.expect("after the free days", "")
	if _, startsAt := p.subscribe("team"); !startsAt.IsZero() {
		t.Fatalf("the money was counted again: %v", startsAt)
	}
}

func TestPlanChange_MoveToSoloWaitsForTheNextPeriod(t *testing.T) {
	p := newPlanTest(t)
	team, _ := p.subscribe("team")
	end := time.Now().Add(20 * 24 * time.Hour)
	p.message(team, "active", end)
	solo, startsAt := p.subscribe("solo")
	if !near(startsAt, end) {
		t.Fatalf("Solo starts at %v, want %v", startsAt, end)
	}
	p.message(solo, "authenticated", time.Time{})
	p.expect("until the period ends", "team", solo)
	state := p.call("GET", "billing/subscription", "", http.StatusOK)
	if state["plan"] != "team" || state["next_plan"] != "solo" || state["overdue"] != false {
		t.Fatalf("the owner sees %v", state)
	}

	// The owner changes their mind. That is a new approval too.
	keep, startsAt := p.subscribe("team")
	if !near(startsAt, end) {
		t.Fatalf("Team is charged again at %v, want %v", startsAt, end)
	}
	p.message(keep, "authenticated", time.Time{})
	p.expect("staying on Team", "team", keep)
	solo, _ = p.subscribe("solo")
	p.message(solo, "authenticated", time.Time{})

	// The period ends. Solo works before Razorpay has reported the charge.
	past := time.Now().Add(-time.Hour).UTC()
	p.db.Model(&models.Subscription{}).Where("paid_until IS NOT NULL").Update("paid_until", past)
	p.expect("at the change", "solo", solo)
	p.message(solo, "active", past.Add(month))
	p.expect("after the charge", "solo", solo)
}

func TestPlanChange_CancelKeepsThePaidTime(t *testing.T) {
	p := newPlanTest(t)
	p.call("POST", "billing/cancel", "", http.StatusConflict)
	team, _ := p.subscribe("team")
	end := time.Now().Add(20 * 24 * time.Hour)
	p.message(team, "active", end)
	unpaid, _ := p.subscribe("solo")
	p.razorpay.down = true
	p.call("POST", "billing/cancel", "", http.StatusServiceUnavailable)
	p.razorpay.down = false
	state := p.call("POST", "billing/cancel", "", http.StatusOK)
	if state["plan"] != "team" || state["next_plan"] != "" {
		t.Fatalf("the owner sees %v", state)
	}
	p.expect("until the end", "team")
	if p.razorpay.subscriptions[unpaid]["status"] != "cancelled" {
		t.Fatal("an open payment window still works")
	}

	// Coming back costs nothing before the paid time ends.
	if _, startsAt := p.subscribe("team"); !near(startsAt, end) {
		t.Fatalf("charged again at %v, want %v", startsAt, end)
	}
	p.db.Model(&models.Subscription{}).Where("razorpay_id = ?", team).Update("paid_until", time.Now().Add(-time.Minute).UTC())
	p.db.Model(&models.Subscription{}).Where("status = ?", "created").Update("status", "expired")
	if rules, err := teamrules.LoadOne(context.Background(), p.db, p.team.ID); err != nil || rules.Plan != "" {
		t.Fatalf("after the end: %q, %v", rules.Plan, err)
	}
}

func TestPlanChange_PayingAfterAFailure(t *testing.T) {
	for _, recovers := range []bool{false, true} {
		t.Run(fmt.Sprintf("old one recovers %v", recovers), func(t *testing.T) {
			p := newPlanTest(t)
			old, _ := p.subscribe("team")
			end := time.Now().Add(-2 * 24 * time.Hour)
			p.message(old, "active", end)
			p.message(old, "pending", time.Time{})
			p.expect("while late", "team", old)
			state := p.call("GET", "billing/subscription", "", http.StatusOK)
			if state["plan"] != "team" || state["overdue"] != true || state["pauses_at"] == nil {
				t.Fatalf("the owner sees %v", state)
			}
			again, startsAt := p.subscribe("team")
			if !startsAt.IsZero() {
				t.Fatalf("charged later, at %v", startsAt)
			}
			if recovers {
				// Razorpay's own retry works while the payment window is open.
				p.db.Model(&models.Subscription{}).Where("razorpay_id = ?", again).Update("created_at", time.Now().Add(-time.Minute).UTC())
				p.message(old, "active", end.Add(month))
				p.expect("after the retry", "team", old)
				return
			}
			p.message(again, "authenticated", time.Time{})
			p.expect("approved but not paid", "team", old, again)
			p.message(again, "active", time.Now().Add(month))
			p.expect("after paying", "team", again)
		})
	}
}

func TestPlanChange_RefusedAroundARenewal(t *testing.T) {
	p := newPlanTest(t)
	solo, _ := p.subscribe("solo")
	p.message(solo, "active", time.Now().Add(30*time.Minute))
	if body := p.call("POST", "billing/subscribe", `{"plan":"team"}`, http.StatusConflict); !strings.Contains(fmt.Sprint(body["error"]), "renews within the hour") {
		t.Fatal(body)
	}
}

func TestPlanChange_FinishesLaterWhenRazorpayIsDown(t *testing.T) {
	p := newPlanTest(t)
	team, _ := p.subscribe("team")
	p.message(team, "active", time.Now().Add(20*24*time.Hour))
	solo, _ := p.subscribe("solo")
	p.razorpay.down = true
	p.message(solo, "authenticated", time.Time{})
	p.razorpay.down = false
	p.expect("while Razorpay is down", "team", team, solo)
	if err := p.jobs.SettleAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	p.expect("an hour later", "team", solo)
}

func TestSuspendTeam_EndsPayments(t *testing.T) {
	p := newPlanTest(t)
	team, _ := p.subscribe("team")
	p.message(team, "active", time.Now().Add(20*24*time.Hour))
	p.razorpay.down = true
	if status, _, _ := callJSON(t, p.srv, "POST", "/api/v1/team/suspend", `{"slug":"acme","reason":"spam"}`, p.staff, ""); status != http.StatusOK {
		t.Fatalf("suspending while Razorpay is down got %d", status)
	}
	p.razorpay.down = false
	if err := p.jobs.SettleAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rules := p.expect("after suspending", "team"); !rules.Suspended {
		t.Fatal("not suspended")
	}
	p.call("POST", "billing/subscribe", `{"plan":"solo"}`, http.StatusForbidden)
}

func TestDeleteTeam_EndsPayments(t *testing.T) {
	p := newPlanTest(t)
	team, _ := p.subscribe("team")
	p.message(team, "active", time.Now().Add(20*24*time.Hour))
	p.subscribe("solo")
	p.call("DELETE", "team/", `{"name":"Acne"}`, http.StatusBadRequest)
	p.razorpay.down = true
	if body := p.call("DELETE", "team/", `{"name":"Acme"}`, http.StatusServiceUnavailable); body["code"] != "billing_not_stopped" {
		t.Fatal(body)
	}
	p.razorpay.down = false
	p.expect("before deleting", "team", "sub_1", "sub_2")
	p.call("DELETE", "team/", `{"name":"Acme"}`, http.StatusOK)
	for id, subscription := range p.razorpay.subscriptions {
		if subscription["status"] != "cancelled" {
			t.Errorf("%s is %v", id, subscription["status"])
		}
	}
}

func TestRefund(t *testing.T) {
	refund := func(p *planTest, session *models.Session, payment string, want int) {
		p.t.Helper()
		if status, body, _ := callJSON(p.t, p.srv, "POST", "/api/v1/staff/refunds", fmt.Sprintf(`{"payment_id":%q}`, payment), session, p.team.Slug); status != want {
			p.t.Fatalf("refund of %s: %d %v, want %d", payment, status, body, want)
		}
	}
	payments := func(p *planTest) (ids []string) {
		p.db.Model(&models.Invoice{}).Order("id").Pluck("razorpay_payment_id", &ids)
		return ids
	}

	t.Run("ends the plan", func(t *testing.T) {
		p := newPlanTest(t)
		solo, _ := p.subscribe("solo")
		p.message(solo, "active", time.Now().Add(month))
		team, _ := p.subscribe("team")
		p.message(team, "authenticated", time.Time{})
		id := payments(p)[0]
		refund(p, p.session, id, http.StatusForbidden)
		refund(p, p.staff, "pay_missing", http.StatusNotFound)
		refund(p, p.staff, "", http.StatusBadRequest)
		p.expect("before", "team", team)
		refund(p, p.staff, id, http.StatusOK)
		refund(p, p.staff, id, http.StatusOK)
		p.expect("after", "")
		if want := []string{"/v1/payments/" + id + "/refund refund-" + id}; !slices.Equal(p.razorpay.refunds, want) {
			t.Fatalf("refunds %v", p.razorpay.refunds)
		}
		var invoice models.Invoice
		p.db.First(&invoice)
		if invoice.RefundedAt == nil || invoice.RazorpayRefundID != "rfnd_1" {
			t.Fatalf("invoice %+v", invoice)
		}
	})
	t.Run("of a second charge keeps the plan", func(t *testing.T) {
		p := newPlanTest(t)
		solo, _ := p.subscribe("solo")
		p.message(solo, "active", time.Now().Add(24*time.Hour))
		team, _ := p.subscribe("team")
		p.message(team, "authenticated", time.Time{})
		// Solo was charged while it was being replaced.
		p.message(solo, "active", time.Now().Add(24*time.Hour+month))
		p.razorpay.setStatus(solo, "cancelled")
		refund(p, p.staff, payments(p)[1], http.StatusOK)
		p.expect("after", "team", team)
	})
	t.Run("of an old payment keeps a later plan", func(t *testing.T) {
		for _, plans := range [][2]string{{"solo", "team"}, {"team", "solo"}} {
			t.Run(plans[1], func(t *testing.T) {
				p := newPlanTest(t)
				old, _ := p.subscribe(plans[0])
				p.message(old, "active", time.Now().Add(20*24*time.Hour))
				p.call("POST", "billing/cancel", "", http.StatusOK)
				ago := func(days int) time.Time { return time.Now().AddDate(0, 0, -days).UTC() }
				p.db.Model(&models.Invoice{}).Where("1 = 1").Updates(map[string]any{"created_at": ago(90), "period_start": ago(90), "period_end": ago(60)})
				p.db.Model(&models.Subscription{}).Where("1 = 1").Updates(map[string]any{"created_at": ago(90), "paid_until": ago(60)})

				current, _ := p.subscribe(plans[0])
				p.message(current, "active", time.Now().Add(20*24*time.Hour))
				next, _ := p.subscribe(plans[1])
				p.message(next, "authenticated", time.Time{})
				refund(p, p.staff, payments(p)[0], http.StatusOK)
				p.expect("after the old refund", "team", next)
				refund(p, p.staff, payments(p)[1], http.StatusOK)
				p.expect("after both refunds", "")
			})
		}
	})
	t.Run("while the owner opens a new window", func(t *testing.T) {
		// The refund command runs in another process, so the lock is not shared.
		for _, approved := range []string{"before the refund is saved", "after the refund is saved", "after, with Razorpay down"} {
			t.Run(approved, func(t *testing.T) {
				p := newPlanTest(t)
				team, _ := p.subscribe("team")
				p.message(team, "active", time.Now().Add(20*24*time.Hour))
				var next string
				p.razorpay.onRefund = func() {
					next, _ = p.subscribe("team")
					if approved == "before the refund is saved" {
						p.message(next, "authenticated", time.Time{})
					}
				}
				if _, err := p.jobs.Refund(context.Background(), payments(p)[0]); err != nil || next == "" {
					t.Fatalf("new subscription %q, error %v", next, err)
				}
				p.expect("after the refund", "")

				// The window was still being prepared when the refund was saved.
				if approved != "before the refund is saved" {
					p.razorpay.subscriptions[next]["status"] = "created"
					p.db.Model(&models.Subscription{}).Where("razorpay_id = ?", next).Updates(map[string]any{"status": "created", "paid_until": nil})
					p.razorpay.down = approved == "after, with Razorpay down"
					p.message(next, "authenticated", time.Time{})
					if p.razorpay.down {
						p.razorpay.down = false
						p.expect("until Razorpay is back", "", next)
						if err := p.jobs.SettleAll(context.Background()); err != nil {
							t.Fatal(err)
						}
					}
					p.expect("after approving", "")
				}
				if _, startsAt := p.subscribe("team"); !startsAt.IsZero() {
					t.Fatalf("refunded time still counts, first charge %v", startsAt)
				}
			})
		}
	})
	t.Run("of an earlier month keeps the plan", func(t *testing.T) {
		p := newPlanTest(t)
		solo, _ := p.subscribe("solo")
		p.message(solo, "active", time.Now().Add(24*time.Hour))
		p.message(solo, "active", time.Now().Add(24*time.Hour+month))
		refund(p, p.staff, payments(p)[0], http.StatusOK)
		p.expect("after", "solo", solo)
	})
}

func TestPaymentReminders(t *testing.T) {
	p := newPlanTest(t)
	port, mail, _ := startMailServer(t)
	reminders := services.NewPaymentReminderService(p.db, &serverConfig.AdminConfig{
		Domain: "app.example.com", SMTP: serverConfig.SMTPConfig{Host: "127.0.0.1", Port: port, From: "hello@example.com"},
	})
	send := func(late time.Duration) string {
		t.Helper()
		p.db.Model(&models.Subscription{}).Where("razorpay_id = ?", "sub_1").Update("paid_until", time.Now().Add(-late).UTC())
		for range 2 {
			if err := reminders.Send(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		var all string
		for len(mail) > 0 {
			all += <-mail
		}
		return all
	}
	const day = 24 * time.Hour
	team, _ := p.subscribe("team")
	p.message(team, "active", time.Now().Add(day))
	// A UPI renewal can take 36 hours without having failed.
	if got := send(-time.Hour) + send(2*time.Hour) + send(47*time.Hour); got != "" {
		t.Fatalf("a normal renewal sent\n%s", got)
	}
	if state := p.call("GET", "billing/subscription", "", http.StatusOK); state["plan"] != "team" || state["overdue"] != false {
		t.Fatalf("during a normal renewal the owner sees %v", state)
	}
	p.message(team, "pending", time.Time{})
	for _, step := range []struct {
		late time.Duration
		want string
	}{{2 * time.Hour, "payment failed"}, {day, ""}, {3*day + time.Hour, "payment failed"}, {5 * day, ""}, {6*day + time.Hour, "payment failed"}, {7*day + time.Hour, "tunnels are paused"}, {8 * day, ""}, {20 * day, ""}} {
		got := send(step.late)
		if step.want == "" && got != "" || !strings.Contains(got, step.want) || strings.Count(got, "Subject:") > 1 {
			t.Fatalf("%v late: want %q, got\n%s", step.late, step.want, got)
		}
		if step.want != "" && !strings.Contains(got, "https://app.example.com/acme/billing") {
			t.Fatalf("no link in\n%s", got)
		}
	}

	// The next failure starts over. A plan from staff, a suspension or
	// cancelling stops the emails.
	p.message(team, "active", time.Now().Add(month))
	p.message(team, "halted", time.Time{})
	model := func(value any) *gorm.DB { return p.db.Model(value).Where("1 = 1") }
	model(&models.Team{}).Update("given_plan", "team")
	if got := send(time.Hour); got != "" {
		t.Fatalf("with a plan from staff\n%s", got)
	}
	model(&models.Team{}).Updates(map[string]any{"given_plan": "", "suspended_at": time.Now().UTC()})
	if got := send(time.Hour); got != "" {
		t.Fatalf("while suspended\n%s", got)
	}
	model(&models.Team{}).Update("suspended_at", nil)
	if got := send(time.Hour); !strings.Contains(got, "payment failed") {
		t.Fatalf("the next failure sent\n%s", got)
	}
	p.call("POST", "billing/cancel", "", http.StatusOK)
	if got := send(4 * day); got != "" {
		t.Fatalf("after cancelling\n%s", got)
	}
}

// Razorpay's message about a failure can be lost.
func TestLateWithoutAMessage(t *testing.T) {
	p := newPlanTest(t)
	team, _ := p.subscribe("team")
	p.message(team, "active", time.Now().Add(-49*time.Hour))
	if state := p.call("GET", "billing/subscription", "", http.StatusOK); state["plan"] != "team" || state["overdue"] != true {
		t.Fatalf("the owner sees %v", state)
	}
}

func TestBillingOverview(t *testing.T) {
	p := newPlanTest(t)
	get := func() map[string]any { return p.call("GET", "billing/overview", "", http.StatusOK) }
	if got := get(); got["usage"] != nil || len(got["invoices"].([]any)) != 0 {
		t.Errorf("without a plan got %v", got)
	}

	id, _ := p.subscribe("team")
	p.message(id, "active", time.Now().Add(month))
	other := CreateTestUser(t, p.db, "other@example.com", false)
	otherTeam, otherMember := CreateTeamAndTeamUser(t, p.db, "Other", other, models.RoleOwner)
	for i, row := range []models.Connection{
		{TeamID: p.team.ID, Type: "http", Status: models.ConnectionStatusActive},
		{TeamID: p.team.ID, Type: "http", Status: models.ConnectionStatusClosed},
		{TeamID: p.team.ID, Type: "tcp", Status: models.ConnectionStatusActive},
		{TeamID: otherTeam.ID, Type: "http", Status: models.ConnectionStatusActive},
	} {
		row.ID, row.CreatedByID = fmt.Sprint("connection", i), otherMember.ID
		if err := p.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	invite := models.TeamInvite{TeamID: p.team.ID, Email: "new@example.com", Role: models.RoleMember, TokenHash: "x", ExpiresAt: time.Now().Add(time.Hour).UTC()}
	if err := p.db.Create(&invite).Error; err != nil {
		t.Fatal(err)
	}

	got := get()
	usage := got["usage"].(map[string]any)
	for name, want := range map[string]string{
		"http_tunnels": "map[limit:20 used:1]", "tcp_tunnels": "map[limit:5 used:1]", "custom_domains": "map[limit:1 used:0]",
		"people": "map[limit:10 used:2]", "data": "map[limit:5e+10 used:0]",
	} {
		if fmt.Sprint(usage[name]) != want {
			t.Errorf("%s is %v, want %s", name, usage[name], want)
		}
	}
	invoices := got["invoices"].([]any)
	if len(invoices) != 1 || invoices[0].(map[string]any)["amount"] != float64(49900) || invoices[0].(map[string]any)["plan"] != "team" {
		t.Errorf("unexpected invoices %v", invoices)
	}
}

func TestPlanChange_OnlyForOwnersOnHostedServers(t *testing.T) {
	p := newPlanTest(t)
	admin := CreateTestUser(t, p.db, "admin@example.com", false)
	if err := p.db.Create(&models.TeamUser{TeamID: p.team.ID, UserID: admin.ID, Role: models.RoleAdmin}).Error; err != nil {
		t.Fatal(err)
	}
	session := CreateSessionForUser(t, p.db, admin)
	selfHosted := newBillingServer(t, p.db, false, http.NotFound)
	for _, route := range [][2]string{{"POST", "billing/cancel"}, {"GET", "billing/subscription"}, {"POST", "staff/refunds"}} {
		if status, _, _ := callJSON(t, p.srv, route[0], "/api/v1/"+route[1], `{"payment_id":"x"}`, session, p.team.Slug); status != http.StatusForbidden {
			t.Errorf("an admin got %d for %s", status, route[1])
		}
		if status, body, _ := callJSON(t, selfHosted, route[0], "/api/v1/"+route[1], `{"payment_id":"x"}`, p.staff, p.team.Slug); body != nil && status < 400 {
			t.Errorf("self-hosted %s: %d %v", route[1], status, body)
		}
	}
}
