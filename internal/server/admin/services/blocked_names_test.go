package services

import (
	"testing"

	"github.com/amalshaji/portr/internal/utils"
)

func TestIsBlockedSubdomain(t *testing.T) {
	for _, name := range []string{
		"login", "admin", "api", "www", "portr", "staff", "autodiscover", "wpad", "mail", "smtp", "tunnel",
		"paypal", "pay-pal", "paypa1", "g00gle", "office365", "xn--pypal-4ve",
		"paypal-login", "login-paypal", "secure-login-paypal", "paypallogin", "pay-pal-login", "paypa1-verify",
		"portr-support", "sbi-kyc", "hdfcbank-netbanking",
	} {
		if !IsBlockedSubdomain(name) {
			t.Errorf("%s must be blocked", name)
		}
	}
	for _, name := range []string{
		"acme", "acme-dev", "my-app", "api-dev", "app-dev", "acme-login", "admin-acme", "test", "staging", "demo", "x",
		"stripe-webhook", "github-webhook", "slack-bot", "razorpay-test", "portr-dev",
		"purchase-login", "pineapple", "pineapplelogin", "groups", "abc123",
	} {
		if IsBlockedSubdomain(name) {
			t.Errorf("%s must be allowed", name)
		}
	}
}

// A name that is not written the way names are stored would never match.
func TestBlockedNamesAreValidSubdomains(t *testing.T) {
	for _, list := range [][]string{blockedNames, blockedBrands, lureWords, reservedTeamSlugs} {
		for _, name := range list {
			if utils.ValidateSubdomain(name) != nil {
				t.Errorf("%q can never match", name)
			}
		}
	}
}
