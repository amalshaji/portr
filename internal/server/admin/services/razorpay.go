package services

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const razorpayAPI = "https://api.razorpay.com"

var (
	ErrRazorpayAuth     = errors.New("razorpay refused the API keys")
	ErrRazorpayNotFound = errors.New("razorpay does not know this id")
)

// RazorpayService calls Razorpay's REST API directly. Its Go SDK hides the
// status codes needed to tell refused keys from other failures.
type RazorpayService struct {
	baseURL   string
	keyID     string
	keySecret string
	client    *http.Client

	// plans maps a Portr plan at one price to Razorpay's id. Prices can change
	// while the server runs.
	plansMu sync.Mutex
	plans   map[planKey]string
}

// RazorpaySubscription is the part of Razorpay's subscription that Portr uses.
type RazorpaySubscription struct {
	ID        string `json:"id"`
	PlanID    string `json:"plan_id"`
	Status    string `json:"status"`
	CreatedAt int64  `json:"created_at"`
}

type RazorpaySubscriptionInput struct {
	PlanID string `json:"plan_id"`
	// TotalCount is how many times it renews before it ends by itself.
	TotalCount int   `json:"total_count"`
	ExpireBy   int64 `json:"expire_by"`
	// StartAt is when the first payment is taken. Zero means at once.
	StartAt int64             `json:"start_at,omitempty"`
	Notes   map[string]string `json:"notes"`
}

// razorpayPlan is a price on Razorpay's side. Its price can never change.
type razorpayPlan struct {
	ID       string              `json:"id,omitempty"`
	Period   string              `json:"period"`
	Interval int                 `json:"interval"`
	Item     razorpayPlanItem    `json:"item"`
	Notes    razorpayStringNotes `json:"notes"`
}

type razorpayPlanItem struct {
	Name     string `json:"name"`
	Amount   int    `json:"amount"`
	Currency string `json:"currency"`
}

// razorpayStringNotes reads notes, which Razorpay sends as [] when empty.
type razorpayStringNotes map[string]string

func (n *razorpayStringNotes) UnmarshalJSON(raw []byte) error {
	notes := map[string]string{}
	if json.Unmarshal(raw, &notes) == nil {
		*n = notes
	}
	return nil
}

type planKey struct {
	id, name string
	amount   int
	currency string
}

// NewRazorpayService uses Razorpay's own address when baseURL is empty.
func NewRazorpayService(baseURL, keyID, keySecret string) *RazorpayService {
	if baseURL == "" {
		baseURL = razorpayAPI
	}
	return &RazorpayService{
		baseURL:   baseURL,
		keyID:     keyID,
		keySecret: keySecret,
		client:    &http.Client{Timeout: 10 * time.Second},
		plans:     map[planKey]string{},
	}
}

// KeyID is public: the checkout window needs it in the browser.
func (s *RazorpayService) KeyID() string {
	return s.keyID
}

// MonthlyPlan finds the plan with this price, or creates it the first time.
// Portr owns the prices, so nobody has to copy plan ids from the dashboard.
func (s *RazorpayService) MonthlyPlan(ctx context.Context, id, name string, amount int, currency string) (string, error) {
	s.plansMu.Lock()
	defer s.plansMu.Unlock()
	key := planKey{id: id, name: name, amount: amount, currency: currency}
	if known := s.plans[key]; known != "" {
		return known, nil
	}

	want := razorpayPlan{
		Period: "monthly", Interval: 1,
		Item:  razorpayPlanItem{Name: name, Amount: amount, Currency: currency},
		Notes: razorpayStringNotes{"portr_plan": id},
	}
	var existing struct {
		Items []razorpayPlan `json:"items"`
	}
	if err := s.call(ctx, http.MethodGet, "/v1/plans?count=100", nil, &existing); err != nil {
		return "", err
	}
	for _, plan := range existing.Items {
		if plan.Notes["portr_plan"] == id && plan.Period == want.Period && plan.Interval == want.Interval && plan.Item == want.Item {
			s.plans[key] = plan.ID
			return plan.ID, nil
		}
	}

	var created razorpayPlan
	if err := s.call(ctx, http.MethodPost, "/v1/plans", want, &created); err != nil {
		return "", err
	}
	if created.ID == "" {
		return "", errors.New("razorpay returned a plan without an id")
	}
	s.plans[key] = created.ID
	return created.ID, nil
}

func (s *RazorpayService) CreateSubscription(ctx context.Context, input RazorpaySubscriptionInput) (*RazorpaySubscription, error) {
	return s.subscription(ctx, http.MethodPost, "", input)
}

func (s *RazorpayService) GetSubscription(ctx context.Context, id string) (*RazorpaySubscription, error) {
	return s.subscription(ctx, http.MethodGet, "/"+url.PathEscape(id), nil)
}

// CancelSubscription cancels at once, not at the end of the paid period.
func (s *RazorpayService) CancelSubscription(ctx context.Context, id string) (*RazorpaySubscription, error) {
	return s.subscription(ctx, http.MethodPost, "/"+url.PathEscape(id)+"/cancel", map[string]int{"cancel_at_cycle_end": 0})
}

// Refund gives a whole payment back. Asking again for the same payment does not
// pay it back twice. The id is empty when it was already refunded some other way.
func (s *RazorpayService) Refund(ctx context.Context, paymentID string) (string, error) {
	var refund struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	err := s.send(ctx, http.MethodPost, "/v1/payments/"+url.PathEscape(paymentID)+"/refund", struct{}{}, &refund,
		http.Header{"X-Refund-Idempotency": {"refund-" + paymentID}})
	if err != nil && strings.Contains(err.Error(), "fully refunded already") {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if refund.ID == "" || refund.Status == "failed" {
		return "", fmt.Errorf("razorpay did not refund %s: %q", paymentID, refund.Status)
	}
	return refund.ID, nil
}

func (s *RazorpayService) subscription(ctx context.Context, method, path string, input any) (*RazorpaySubscription, error) {
	var subscription RazorpaySubscription
	if err := s.call(ctx, method, "/v1/subscriptions"+path, input, &subscription); err != nil {
		return nil, err
	}
	if subscription.ID == "" {
		return nil, errors.New("razorpay returned a subscription without an id")
	}
	return &subscription, nil
}

func (s *RazorpayService) call(ctx context.Context, method, path string, input, output any) error {
	return s.send(ctx, method, path, input, output, nil)
}

func (s *RazorpayService) send(ctx context.Context, method, path string, input, output any, headers http.Header) error {
	var body io.Reader
	if input != nil {
		raw, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.baseURL+path, body)
	if err != nil {
		return err
	}
	for name, values := range headers {
		req.Header[name] = values
	}
	req.SetBasicAuth(s.keyID, s.keySecret)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("call razorpay: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read razorpay's answer: %w", err)
	}

	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return ErrRazorpayAuth
	case resp.StatusCode == http.StatusOK:
	// Razorpay answers 400, not 404, for an id it does not know.
	case method == http.MethodGet && (resp.StatusCode == http.StatusNotFound || bytes.Contains(raw, []byte("could not be found"))):
		return ErrRazorpayNotFound
	default:
		return fmt.Errorf("razorpay answered %d: %s", resp.StatusCode, raw)
	}
	if err := json.Unmarshal(raw, output); err != nil {
		return fmt.Errorf("decode razorpay's answer: %w", err)
	}
	return nil
}

// VerifyPayment reports whether Razorpay signed this payment for this
// subscription.
func (s *RazorpayService) VerifyPayment(subscriptionID, paymentID, signature string) bool {
	given, err := hex.DecodeString(signature)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(s.keySecret))
	mac.Write([]byte(paymentID + "|" + subscriptionID))
	return hmac.Equal(given, mac.Sum(nil))
}
