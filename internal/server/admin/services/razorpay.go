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
	"time"
)

const razorpayAPI = "https://api.razorpay.com"

// MinOrderAmount is the smallest amount Razorpay accepts, in paise.
const MinOrderAmount = 100

var (
	ErrRazorpayAuth = errors.New("razorpay refused the API keys")
	ErrOrderAmount  = errors.New("order amount is below the minimum")
)

// RazorpayService calls Razorpay's REST API directly. Its Go SDK hides the
// status codes needed to tell refused keys from other failures.
type RazorpayService struct {
	baseURL   string
	keyID     string
	keySecret string
	client    *http.Client
}

type RazorpayOrder struct {
	ID       string `json:"id"`
	Amount   int    `json:"amount"`
	Currency string `json:"currency"`
}

type RazorpayOrderInput struct {
	Amount   int               `json:"amount"`
	Currency string            `json:"currency"`
	Receipt  string            `json:"receipt"`
	Notes    map[string]string `json:"notes,omitempty"`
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
	}
}

// KeyID is public: the checkout window needs it in the browser.
func (s *RazorpayService) KeyID() string {
	return s.keyID
}

func (s *RazorpayService) CreateOrder(ctx context.Context, input RazorpayOrderInput) (*RazorpayOrder, error) {
	if input.Amount < MinOrderAmount {
		return nil, ErrOrderAmount
	}

	body, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/v1/orders", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(s.keyID, s.keySecret)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("create razorpay order: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return nil, ErrRazorpayAuth
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, fmt.Errorf("read razorpay order: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("razorpay answered %d: %s", resp.StatusCode, raw)
	}

	var order RazorpayOrder
	if err := json.Unmarshal(raw, &order); err != nil {
		return nil, fmt.Errorf("decode razorpay order: %w", err)
	}
	if order.ID == "" {
		return nil, errors.New("razorpay returned an order without an id")
	}
	return &order, nil
}

// VerifyPayment reports whether Razorpay signed this payment for this order.
func (s *RazorpayService) VerifyPayment(orderID, paymentID, signature string) bool {
	given, err := hex.DecodeString(signature)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(s.keySecret))
	mac.Write([]byte(orderID + "|" + paymentID))
	return hmac.Equal(given, mac.Sum(nil))
}
