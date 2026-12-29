package services

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
)

const messageSecret = "message-secret"

type paymentTest struct {
	*PaymentMessageService
	t *testing.T
}

func newPaymentTest(t *testing.T) *paymentTest {
	t.Helper()
	db := newAutoSignupServiceTestDB(t)
	if err := db.AutoMigrate(&models.Subscription{}, &models.Invoice{}); err != nil {
		t.Fatal(err)
	}
	return &paymentTest{PaymentMessageService: NewPaymentMessageService(db, messageSecret, nil), t: t}
}

func signMessage(body string) string {
	mac := hmac.New(sha256.New, []byte(messageSecret))
	mac.Write([]byte(body))
	return hex.EncodeToString(mac.Sum(nil))
}

func (p *paymentTest) send(bodies ...string) {
	p.t.Helper()
	for _, body := range bodies {
		if err := p.Handle(context.Background(), []byte(body), signMessage(body)); err != nil {
			p.t.Fatalf("%v for %s", err, body)
		}
	}
}

const ownNotes = `{"team_id":"7","plan":"team"}`

// The bodies have the shape of the samples in Razorpay's documentation.
func subscriptionMessage(id, event, status, notes string, sentAt int64) string {
	return fmt.Sprintf(`{"entity":"event","account_id":"acc_1","event":"subscription.%s","contains":["subscription"],"created_at":%d,
		"payload":{"subscription":{"entity":{"id":%q,"entity":"subscription","plan_id":"plan_1","status":%q,"current_start":null,"current_end":null,"notes":%s}}}}`,
		event, sentAt, id, status, notes)
}

func chargeMessage(id, payment, paymentStatus, notes string, start, end, sentAt int64) string {
	return fmt.Sprintf(`{"entity":"event","event":"subscription.charged","contains":["subscription","payment"],"created_at":%d,
		"payload":{"subscription":{"entity":{"id":%q,"status":"active","current_start":%d,"current_end":%d,"notes":%s}},
		"payment":{"entity":{"id":%q,"status":%q,"amount":49900,"currency":"INR","method":"upi","invoice_id":"inv_1","captured":"1","notes":[],"created_at":%d}}}}`,
		sentAt, id, start, end, notes, payment, paymentStatus, sentAt)
}

func (p *paymentTest) state() string {
	p.t.Helper()
	var subscriptions []models.Subscription
	var invoices []models.Invoice
	if err := errors.Join(p.db.Order("razorpay_id").Find(&subscriptions).Error, p.db.Order("razorpay_payment_id").Find(&invoices).Error); err != nil {
		p.t.Fatal(err)
	}
	lines := []string{}
	for _, s := range subscriptions {
		until := int64(0)
		if s.PaidUntil != nil {
			until = s.PaidUntil.Unix()
		}
		lines = append(lines, fmt.Sprintf("%s team %d %s %s until %d", s.RazorpayID, s.TeamID, s.Plan, s.Status, until))
	}
	for _, i := range invoices {
		lines = append(lines, fmt.Sprintf("%s team %d %s %d %s %s %d-%d", i.RazorpayPaymentID, i.TeamID, i.Plan, i.Amount, i.Currency, i.Method, i.PeriodStart.Unix(), i.PeriodEnd.Unix()))
	}
	return strings.Join(lines, "\n")
}

func TestPaymentMessages_AnyOrderEndsTheSame(t *testing.T) {
	messages := []string{
		subscriptionMessage("sub_1", "authenticated", "authenticated", ownNotes, 100),
		subscriptionMessage("sub_1", "activated", "active", ownNotes, 100),
		chargeMessage("sub_1", "pay_1", "captured", ownNotes, 100, 1000, 100),
		chargeMessage("sub_1", "pay_2", "captured", ownNotes, 1000, 2000, 1000),
		subscriptionMessage("sub_1", "pending", "pending", ownNotes, 2000),
		subscriptionMessage("sub_1", "halted", "halted", ownNotes, 2300),
		subscriptionMessage("sub_1", "cancelled", "cancelled", ownNotes, 2400),
	}
	want := "sub_1 team 7 team cancelled until 2000\npay_1 team 7 team 49900 INR upi 100-1000\npay_2 team 7 team 49900 INR upi 1000-2000"
	random := rand.New(rand.NewPCG(1, 2))
	for round := range 30 {
		p := newPaymentTest(t)
		// Every message arrives twice.
		order := append(append([]string{}, messages...), messages...)
		if round > 0 {
			random.Shuffle(len(order), func(a, b int) { order[a], order[b] = order[b], order[a] })
		}
		p.send(order...)
		if got := p.state(); got != want {
			t.Fatalf("round %d:\n%s\nwant:\n%s", round, got, want)
		}
		p.db.Where("1 = 1").Delete(&models.Invoice{})
		p.db.Where("1 = 1").Delete(&models.Subscription{})
	}
}

func TestPaymentMessages_StatusFollowsTheNewestMessage(t *testing.T) {
	p := newPaymentTest(t)
	expect := func(status string) {
		t.Helper()
		if got := p.state(); !strings.Contains(got, " "+status+" ") {
			t.Fatalf("state %q, want %s", got, status)
		}
	}
	p.send(subscriptionMessage("sub_1", "pending", "pending", ownNotes, 200))
	p.send(subscriptionMessage("sub_1", "activated", "active", ownNotes, 100))
	expect("pending")
	p.send(subscriptionMessage("sub_1", "activated", "active", ownNotes, 300))
	expect("active")
	// Nothing brings a cancelled subscription back.
	p.send(subscriptionMessage("sub_1", "cancelled", "cancelled", ownNotes, 250))
	p.send(subscriptionMessage("sub_1", "activated", "active", ownNotes, 400))
	expect("cancelled")
}

func TestPaymentMessages_ChangeNothing(t *testing.T) {
	p := newPaymentTest(t)
	good := chargeMessage("sub_1", "pay_1", "captured", ownNotes, 100, 1000, 100)
	for name, signature := range map[string]string{
		"none":             "",
		"not hex":          "zz",
		"another message":  signMessage(good + " "),
		"cut short":        signMessage(good)[:32],
		"the wrong secret": strings.Repeat("ab", 32),
	} {
		if err := p.Handle(context.Background(), []byte(good), signature); !errors.Is(err, ErrPaymentSignature) {
			t.Errorf("signature is %s: %v", name, err)
		}
	}
	unset := NewPaymentMessageService(p.db, "", nil)
	if err := unset.Handle(context.Background(), []byte(good), hex.EncodeToString(hmac.New(sha256.New, nil).Sum(nil))); !errors.Is(err, ErrPaymentSignature) {
		t.Errorf("without a secret: %v", err)
	}

	p.send(
		"not json",
		`{"event":"payment.captured","created_at":100,"payload":{"payment":{"entity":{"id":"pay_9","status":"captured","amount":100,"notes":{"team":"acme","plan":"team"}}}}}`,
		subscriptionMessage("sub_2", "activated", "active", `[]`, 100),
		subscriptionMessage("sub_2", "activated", "active", `{"team":"acme","plan":"team"}`, 100),
		subscriptionMessage("sub_2", "activated", "active", `{"team_id":"7","plan":"gold"}`, 100),
		subscriptionMessage("sub_2", "activated", "active", `{"team_id":"0","plan":"team"}`, 100),
		subscriptionMessage("sub_2", "activated", "surprise", ownNotes, 100),
	)
	if got := p.state(); got != "" {
		t.Fatalf("something changed:\n%s", got)
	}

	// Money that was not taken pays for nothing.
	p.send(chargeMessage("sub_1", "pay_1", "authorized", ownNotes, 100, 1000, 100))
	if got := p.state(); got != "sub_1 team 7 team active until 0" {
		t.Fatalf("after an authorized payment:\n%s", got)
	}
	// A subscription stays with its team.
	p.send(chargeMessage("sub_1", "pay_2", "captured", `{"team_id":8,"plan":"team"}`, 100, 1000, 200))
	if got := p.state(); got != "sub_1 team 7 team active until 0" {
		t.Fatalf("after another team's message:\n%s", got)
	}
}

func TestPaidSubscription(t *testing.T) {
	p := newPaymentTest(t)
	p.send(
		chargeMessage("sub_1", "pay_1", "captured", `{"team_id":"7","plan":"solo"}`, 100, 2000, 100),
		chargeMessage("sub_2", "pay_2", "captured", ownNotes, 500, 1500, 500),
		subscriptionMessage("sub_1", "cancelled", "cancelled", `{"team_id":"7","plan":"solo"}`, 600),
		subscriptionMessage("sub_3", "activated", "active", `{"team_id":"8","plan":"team"}`, 100),
	)
	for _, step := range []struct {
		team uint
		at   int64
		want string
	}{
		{7, 1000, "sub_2"},
		{7, 1500, "sub_1"}, // cancelled, but paid for until 2000
		{7, 2000, ""},
		{8, 1000, ""},
	} {
		got := ""
		paid, err := PaidSubscription(p.db, step.team, time.Unix(step.at, 0))
		if err != nil {
			t.Fatal(err)
		}
		if paid != nil {
			got = paid.RazorpayID
		}
		if got != step.want {
			t.Errorf("team %d at %d: %q, want %q", step.team, step.at, got, step.want)
		}
	}
}
