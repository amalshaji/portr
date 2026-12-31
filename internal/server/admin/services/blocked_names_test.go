package services

import (
	"strings"
	"testing"

	"github.com/amalshaji/portr/internal/utils"
)

func TestIsBlockedSubdomain(t *testing.T) {
	for _, name := range []string{
		"login", "admin", "api", "www", "portr", "staff", "autodiscover", "wpad", "mail", "smtp", "tunnel",
		"paypal", "pay-pal", "paypa1", "g00gle", "office365", "xn--pypal-4ve",
		"paypal-login", "login-paypal", "secure-login-paypal", "paypallogin", "pay-pal-login", "paypa1-verify",
		"logout", "sign-out", "status", "uptime",
		"portr-support", "portr-dev", "portrdashboard", "getportr", "my-portr-app", "p0rtr", "por7r-login", "po-rtr", "supportportr", "sbi-kyc", "hdfcbank-netbanking",
	} {
		if !IsBlockedSubdomain(name) {
			t.Errorf("%s must be blocked", name)
		}
	}
	for _, name := range []string{
		"acme", "acme-dev", "my-app", "api-dev", "app-dev", "acme-login", "admin-acme", "test", "staging", "demo", "x",
		"stripe-webhook", "github-webhook", "slack-bot", "razorpay-test",
		"port", "ports", "porter", "portal", "port-redirect", "portrait-studio", "portraits", "support-requests", "supportrequests",
		"export-reports", "exportrunner", "reportrunner", "transportroutes", "airport-rides", "viewportresize",
		"purchase-login", "pineapple", "pineapplelogin", "groups", "abc123",
	} {
		if IsBlockedSubdomain(name) {
			t.Errorf("%s must be allowed", name)
		}
	}
}

// The names agreed for the hosted server. Only the whole word is blocked.
func TestAgreedNamesAreBlocked(t *testing.T) {
	for _, name := range strings.Fields(`
		login logout signin signup register auth oauth sso password verify account invite
		app dashboard console admin settings api docs blog status about www
		billing pricing pay payment checkout
		support help security abuse legal privacy terms official staff
		mail smtp webmail postmaster root system proxy vpn wpad autodiscover
		portr tunnel uptime`) {
		if !IsBlockedSubdomain(name) {
			t.Errorf("%s must be blocked", name)
		}
		if name != "portr" && IsBlockedSubdomain("acme-"+name) {
			t.Errorf("acme-%s must be allowed", name)
		}
	}
}

// A name that is not written the way names are stored would never match.
func TestBlockedNamesAreValidSubdomains(t *testing.T) {
	for _, list := range [][]string{blockedNames, blockedBrands, lureWords, signOutNames, reservedTeamSlugs} {
		for _, name := range list {
			if utils.ValidateSubdomain(name) != nil {
				t.Errorf("%q can never match", name)
			}
		}
	}
}
