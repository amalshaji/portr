package services

import (
	"errors"
	"slices"
	"strings"

	"github.com/amalshaji/portr/internal/server/admin/models"
)

var ErrSubdomainBlocked = errors.New("subdomain is blocked")

const BlockedSubdomainMessage = "This subdomain can't be used, because it could be mistaken for Portr or another company. Choose a different one"

// blockedNames, together with reservedTeamSlugs, are names that visitors or
// software would take for Portr's own, or that computers look up on their own.
var blockedNames = []string{
	"administrator", "autoconfig", "autodiscover", "broadcasthost", "cdn",
	"checkout", "console", "dns", customDomainTargets, "email", "ftp", "gateway", "hostmaster",
	"imap", "internal", "isatap", "localdomain", "localhost", "log-in", "logon",
	"mail", "mx", "ns", "ns1", "ns2", "oauth", "password", "pay", "payment",
	"payments", "pop", "pop3", "postmaster", "proxy", "register", "root",
	"secure", "sign-in", "sign-up", "signin", "smtp", "ssh", "sso", "system",
	"tunnel", "tunnels", "uptime", "verify", "vpn", "webmail", "webmaster", "wpad", "ws",
}

// blockedBrands are often imitated to steal passwords. They are blocked on
// their own and next to one of the lureWords, so stripe-webhook still works.
var blockedBrands = []string{
	"aadhaar", "adobe", "airtel", "amazon", "americanexpress", "amex",
	"anthropic", "apple", "aws", "axisbank", "bankofamerica", "barclays",
	"binance", "chase", "chatgpt", "citibank", "claude", "cloudflare",
	"coinbase", "dhl", "digilocker", "discord", "docusign", "dropbox", "epfo",
	"facebook", "fedex", "flipkart", "github", "gitlab", "gmail", "google",
	"googlepay", "gpay", "groww", "hdfc", "hdfcbank", "hotmail", "hsbc",
	"icici", "icicibank", "icloud", "incometax", "instagram", "irctc", "jio",
	"kotak", "linkedin", "mastercard", "metamask", "microsoft", "netflix",
	"npci", "office365", "onedrive", "onlinesbi", "openai", "outlook", "paypal",
	"paytm", "phonepe", "portr", "razorpay", "roblox", "sbi", "sharepoint",
	"slack", "snapchat", "spotify", "stripe", "telegram", "tiktok", "twitter",
	"uidai", "upi", "usps", "visa", "wellsfargo", "whatsapp", "youtube",
	"zerodha",
}

var lureWords = []string{
	"account", "accounts", "bank", "banking", "customer", "help", "kyc",
	"login", "logon", "netbanking", "official", "password", "recover",
	"recovery", "refund", "secure", "security", "signin", "support", "unlock",
	"verification", "verify", "wallet",
}

// signOutNames are other ways to write logout.
var signOutNames = []string{"log-out", "logoff", "sign-out", "signout"}

var lookalikeDigits = strings.NewReplacer("0", "o", "1", "l", "3", "e", "4", "a", "5", "s", "7", "t")

// IsBlockedSubdomain reports whether hosted servers refuse a name that is
// otherwise valid.
func IsBlockedSubdomain(name string) bool {
	return slices.Contains(blockedNames, name) ||
		slices.Contains(reservedTeamSlugs, name) ||
		strings.HasPrefix(name, "xn--") || // shows as other letters in a browser
		slices.Contains(signOutNames, name) ||
		imitatesPortr(name) || imitatesPortr(lookalikeDigits.Replace(name)) ||
		imitatesBrand(name) || imitatesBrand(lookalikeDigits.Replace(name))
}

// portWords leaves out ordinary words, because names such as supportrequests
// and portrait have the letters of Portr in them.
var portWords = strings.NewReplacer(
	"airport", "-", "export", "-", "import", "-", "passport", "-", "portrait", "-",
	"portray", "-", "report", "-", "support", "-", "transport", "-", "viewport", "-",
)

func imitatesPortr(name string) bool {
	return strings.Contains(portWords.Replace(name), "portr") || strings.ReplaceAll(name, "-", "") == "portr"
}

// mayNotUse reports whether the member is refused a blocked name. Staff may use
// them, for example for a tunnel that monitoring checks.
func mayNotUse(teamUser *models.TeamUser, subdomain string) bool {
	return IsBlockedSubdomain(subdomain) && !teamUser.User.IsSuperuser
}

func imitatesBrand(name string) bool {
	joined := strings.ReplaceAll(name, "-", "")
	if slices.Contains(blockedBrands, joined) {
		return true
	}

	hasBrand, hasLure := false, false
	for _, word := range append(strings.Split(name, "-"), joined) {
		hasBrand = hasBrand || slices.Contains(blockedBrands, word)
		hasLure = hasLure || slices.Contains(lureWords, word)
		// Both in one word, such as paypallogin.
		for _, lure := range lureWords {
			before, isSuffix := strings.CutSuffix(word, lure)
			after, isPrefix := strings.CutPrefix(word, lure)
			if (isSuffix && slices.Contains(blockedBrands, before)) || (isPrefix && slices.Contains(blockedBrands, after)) {
				return true
			}
		}
	}
	return hasBrand && hasLure
}
