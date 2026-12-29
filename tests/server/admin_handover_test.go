package server_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	serverConfig "github.com/amalshaji/portr/internal/server/config"
)

type handoverTest struct {
	*planTest
	mail         chan string
	stopMail     func()
	heir         *models.TeamUser
	heirSession  *models.Session
	other        *models.TeamUser
	otherSession *models.Session
}

func newHandoverTest(t *testing.T, billing bool) *handoverTest {
	t.Helper()
	h := &handoverTest{planTest: newPlanTest(t)}
	var port int
	port, h.mail, h.stopMail = startMailServer(t)
	api := httptest.NewServer(h.razorpay)
	t.Cleanup(api.Close)
	h.srv = NewTestServerWithConfig(t, h.db, func(cfg *serverConfig.AdminConfig) {
		cfg.Hosted = true
		cfg.Transport = serverConfig.TransportWebSocket
		cfg.SMTP = serverConfig.SMTPConfig{Host: "127.0.0.1", Port: port, From: "hello@example.com"}
		if billing {
			cfg.Razorpay = serverConfig.RazorpayConfig{KeyID: "rzp_test_x", KeySecret: billingSecret, WebhookSecret: "message-secret", APIURL: api.URL}
		}
	})
	join := func(email, role string) (*models.TeamUser, *models.Session) {
		user := CreateTestUser(t, h.db, email, false)
		member := &models.TeamUser{TeamID: h.team.ID, UserID: user.ID, Role: role}
		if err := h.db.Create(member).Error; err != nil {
			t.Fatal(err)
		}
		return member, CreateSessionForUser(t, h.db, user)
	}
	h.heir, h.heirSession = join("heir@example.com", models.RoleMember)
	h.other, h.otherSession = join("other@example.com", models.RoleAdmin)
	return h
}

func (h *handoverTest) do(session *models.Session, method, path, body string, want int, code string) map[string]any {
	h.t.Helper()
	status, response, _ := callJSON(h.t, h.srv, method, "/api/v1/team/handover"+path, body, session, h.team.Slug)
	if got, _ := response["code"].(string); status != want || got != code {
		h.t.Fatalf("%s %s: %d %v, want %d %s", method, path, status, response, want, code)
	}
	return response
}

func (h *handoverTest) ask(member *models.TeamUser) {
	h.t.Helper()
	h.do(h.session, "POST", "", fmt.Sprintf(`{"member_id":%d}`, member.ID), http.StatusCreated, "")
}

// accept returns the subscription that the new owner has to approve.
func (h *handoverTest) accept() (string, time.Time) {
	h.t.Helper()
	body := h.do(h.heirSession, "POST", "/accept", "", http.StatusOK, "")
	id, _ := body["subscription_id"].(string)
	if (id == "") != (body["accepted"] == true) {
		h.t.Fatalf("answer %v", body)
	}
	startsAt, _ := body["starts_at"].(string)
	at, _ := time.Parse(time.RFC3339, startsAt)
	return id, at
}

func (h *handoverTest) roles(when, owner, heir string) {
	h.t.Helper()
	for id, want := range map[uint]string{h.owner.ID: owner, h.heir.ID: heir, h.other.ID: models.RoleAdmin} {
		var member models.TeamUser
		if err := h.db.First(&member, id).Error; err != nil || member.Role != want {
			h.t.Fatalf("%s: member %d is %q, want %q, error %v", when, id, member.Role, want, err)
		}
	}
}

func TestHandover_WithoutPayments(t *testing.T) {
	for _, billing := range []bool{true, false} {
		t.Run(fmt.Sprintf("billing %v", billing), func(t *testing.T) {
			h := newHandoverTest(t, billing)
			none := func(session *models.Session) {
				t.Helper()
				if got := h.do(session, "GET", "", "", http.StatusOK, ""); got["request"] != nil {
					t.Fatalf("request %v", got)
				}
			}
			none(h.session)
			h.do(h.heirSession, "POST", "/accept", "", http.StatusNotFound, "request_gone")
			h.do(h.session, "DELETE", "", "", http.StatusNotFound, "request_gone")
			// Only the owner can ask, and only somebody else in the team.
			ask := fmt.Sprintf(`{"member_id":%d}`, h.heir.ID)
			h.do(h.otherSession, "POST", "", ask, http.StatusForbidden, "owner_required")
			h.do(h.heirSession, "POST", "", ask, http.StatusForbidden, "owner_required")
			h.do(h.session, "POST", "", fmt.Sprintf(`{"member_id":%d}`, h.owner.ID), http.StatusConflict, "already_owner")
			h.do(h.session, "POST", "", `{"member_id":9999}`, http.StatusNotFound, "member_missing")

			h.ask(h.heir)
			if mail := <-h.mail; !strings.Contains(mail, "To: heir@example.com") || !strings.Contains(mail, "/acme/users") {
				t.Fatalf("mail\n%s", mail)
			}
			h.do(h.session, "POST", "", fmt.Sprintf(`{"member_id":%d}`, h.other.ID), http.StatusConflict, "already_requested")
			h.roles("before accepting", models.RoleOwner, models.RoleMember)
			for session, mine := range map[*models.Session]bool{h.session: false, h.otherSession: false, h.heirSession: true} {
				request, _ := h.do(session, "GET", "", "", http.StatusOK, "")["request"].(map[string]any)
				if request["email"] != "heir@example.com" || request["for_me"] != mine || request["needs_payment"] != false {
					t.Fatalf("request %v", request)
				}
			}
			h.do(h.otherSession, "POST", "/accept", "", http.StatusNotFound, "request_gone")
			h.do(h.otherSession, "DELETE", "", "", http.StatusNotFound, "request_gone")
			// The asked member can refuse.
			h.do(h.heirSession, "DELETE", "", "", http.StatusNoContent, "")
			none(h.heirSession)

			h.ask(h.heir)
			if billing {
				// The old owner had a payment window open.
				h.subscribe("team")
			}
			if id, _ := h.accept(); id != "" {
				t.Fatalf("a team without payments asked for one, %s", id)
			}
			h.roles("after accepting", models.RoleAdmin, models.RoleOwner)
			h.expect("after accepting", "")
			none(h.session)
			h.do(h.session, "POST", "", ask, http.StatusForbidden, "owner_required")
		})
	}
}

func TestHandover_OldRequests(t *testing.T) {
	h := newHandoverTest(t, false)
	h.ask(h.heir)
	h.db.Model(&models.TeamHandover{}).Where("1 = 1").Update("expires_at", time.Now().Add(-time.Minute).UTC())
	h.do(h.heirSession, "POST", "/accept", "", http.StatusNotFound, "request_gone")
	h.ask(h.other)
	// The asked member leaves.
	if err := h.db.Delete(&models.TeamUser{}, h.other.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got := h.do(h.session, "GET", "", "", http.StatusOK, ""); got["request"] != nil {
		t.Fatalf("request %v", got)
	}
	h.stopMail()
	ask := fmt.Sprintf(`{"member_id":%d}`, h.heir.ID)
	h.do(h.session, "POST", "", ask, http.StatusBadGateway, "email_not_sent")
	if got := h.do(h.session, "GET", "", "", http.StatusOK, ""); got["request"] != nil {
		t.Fatalf("a request without an email stayed: %v", got)
	}
}

func TestHandover_SuspendedTeams(t *testing.T) {
	h := newHandoverTest(t, false)
	now := time.Now().UTC()
	h.ask(h.heir)
	h.db.Model(&models.Team{}).Where("id = ?", h.team.ID).Update("suspended_at", now)
	h.do(h.heirSession, "POST", "/accept", "", http.StatusForbidden, "team_suspended")
	h.do(h.session, "DELETE", "", "", http.StatusNoContent, "")
	h.do(h.session, "POST", "", fmt.Sprintf(`{"member_id":%d}`, h.heir.ID), http.StatusForbidden, "team_suspended")

	h.db.Model(&models.Team{}).Where("id = ?", h.team.ID).Update("suspended_at", nil)
	h.ask(h.heir)
	bad := models.Team{Name: "Bad", SuspendedAt: &now}
	h.db.Create(&bad)
	h.db.Create(&models.TeamUser{TeamID: bad.ID, UserID: h.heir.UserID, Role: models.RoleOwner})
	h.do(h.heirSession, "POST", "/accept", "", http.StatusForbidden, "team_suspended")
	h.roles("after refusing", models.RoleOwner, models.RoleMember)
}

func TestHandover_NewOwnerPaysNext(t *testing.T) {
	h := newHandoverTest(t, true)
	old, _ := h.subscribe("team")
	end := time.Now().Add(20 * 24 * time.Hour)
	h.message(old, "active", end)
	h.ask(h.heir)
	if request, _ := h.do(h.heirSession, "GET", "", "", http.StatusOK, "")["request"].(map[string]any); request["needs_payment"] != true {
		t.Fatalf("request %v", request)
	}
	next, startsAt := h.accept()
	if !near(startsAt, end) {
		t.Fatalf("the new owner is charged at %v, want %v", startsAt, end)
	}
	if again, _ := h.accept(); again != next {
		t.Fatalf("another tab got %s, want %s", again, next)
	}
	h.roles("before approving", models.RoleOwner, models.RoleMember)
	h.expect("before approving", "team", old, next)

	h.message(next, "authenticated", time.Time{})
	h.roles("after approving", models.RoleAdmin, models.RoleOwner)
	rules := h.expect("after approving", "team", next)
	if !near(*rules.PlanUntil, end) {
		t.Fatalf("Team until %v, want %v", rules.PlanUntil, end)
	}
	h.call("POST", "billing/cancel", "", http.StatusForbidden)
	h.message(next, "active", end.Add(month))
	h.roles("after the charge", models.RoleAdmin, models.RoleOwner)

	// The new owner can hand it on, also when the message comes twice.
	h.message(next, "active", end.Add(month))
	h.do(h.heirSession, "POST", "", fmt.Sprintf(`{"member_id":%d}`, h.owner.ID), http.StatusCreated, "")
	h.roles("after a repeated message", models.RoleAdmin, models.RoleOwner)
}

func TestHandover_WithALatePayment(t *testing.T) {
	h := newHandoverTest(t, true)
	old, _ := h.subscribe("team")
	h.message(old, "active", time.Now().Add(-2*24*time.Hour))
	h.message(old, "pending", time.Time{})
	h.ask(h.heir)
	next, startsAt := h.accept()
	if !startsAt.IsZero() {
		t.Fatalf("charged later, at %v", startsAt)
	}
	h.message(next, "authenticated", time.Time{})
	h.roles("before the money is taken", models.RoleOwner, models.RoleMember)
	h.expect("before the money is taken", "team", old, next)
	h.message(next, "active", time.Now().Add(month))
	h.roles("after paying", models.RoleAdmin, models.RoleOwner)
	h.expect("after paying", "team", next)
}

func TestHandover_TakenBack(t *testing.T) {
	paid := func(t *testing.T) (*handoverTest, string, string) {
		h := newHandoverTest(t, true)
		old, _ := h.subscribe("team")
		h.message(old, "active", time.Now().Add(20*24*time.Hour))
		h.ask(h.heir)
		next, _ := h.accept()
		return h, old, next
	}
	t.Run("by the owner", func(t *testing.T) {
		h, old, _ := paid(t)
		h.razorpay.down = true
		h.do(h.session, "DELETE", "", "", http.StatusServiceUnavailable, "unavailable")
		h.razorpay.down = false
		h.do(h.session, "DELETE", "", "", http.StatusNoContent, "")
		h.expect("after cancelling", "team", old)
		h.roles("after cancelling", models.RoleOwner, models.RoleMember)
	})
	t.Run("after the approval", func(t *testing.T) {
		h, _, next := paid(t)
		h.razorpay.setStatus(next, "authenticated")
		h.do(h.session, "DELETE", "", "", http.StatusConflict, "payment_pending")
		h.message(next, "authenticated", time.Time{})
		h.roles("after the message", models.RoleAdmin, models.RoleOwner)
		h.expect("after the message", "team", next)
	})
	t.Run("because the member left", func(t *testing.T) {
		h, old, next := paid(t)
		if err := h.db.Delete(&models.TeamUser{}, h.heir.ID).Error; err != nil {
			t.Fatal(err)
		}
		h.razorpay.down = true
		h.message(next, "authenticated", time.Time{})
		h.razorpay.down = false
		if err := h.jobs.SettleAll(context.Background()); err != nil {
			t.Fatal(err)
		}
		h.expect("after the member left", "team", old)
	})
}

func TestHandover_RequestOutlivesItsTimeWhilePaying(t *testing.T) {
	h := newHandoverTest(t, true)
	old, _ := h.subscribe("team")
	h.message(old, "active", time.Now().Add(20*24*time.Hour))
	h.ask(h.heir)
	next, _ := h.accept()
	h.db.Model(&models.TeamHandover{}).Where("1 = 1").Update("expires_at", time.Now().Add(-time.Minute).UTC())
	h.message(next, "authenticated", time.Time{})
	h.roles("after approving", models.RoleAdmin, models.RoleOwner)
	h.expect("after approving", "team", next)
}

func TestHandover_OwnerNeverGetsTheOtherWindow(t *testing.T) {
	h := newHandoverTest(t, true)
	old, _ := h.subscribe("team")
	h.message(old, "active", time.Now().Add(-2*24*time.Hour))
	h.message(old, "halted", time.Time{})
	mine, _ := h.subscribe("team")
	h.ask(h.heir)
	next, _ := h.accept()
	if next == mine || h.razorpay.subscriptions[mine]["status"] != "cancelled" {
		t.Fatalf("the new owner got the old owner's window %s", mine)
	}
	if again, _ := h.subscribe("team"); again == next || h.razorpay.subscriptions[next]["status"] != "cancelled" {
		t.Fatalf("the old owner got the new owner's window %s", next)
	}
}

func TestHandover_OnlyOnHostedServers(t *testing.T) {
	p := newPlanTest(t)
	srv := newBillingServer(t, p.db, false, http.NotFound)
	if status, body, _ := callJSON(t, srv, "POST", "/api/v1/team/handover/accept", "", p.session, p.team.Slug); body != nil && status < 400 {
		t.Fatalf("self-hosted: %d %v", status, body)
	}
}
