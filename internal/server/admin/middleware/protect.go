package middleware

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/valyala/fasthttp"
)

const (
	// Browsers only accept a __Host- cookie from the exact host it belongs to,
	// so no other subdomain can set or replace it.
	SessionCookie = "__Host-portr_session"
	OAuthCookie   = "__Host-portr_oauth"
	csrfCookie    = "__Host-portr_csrf"
	attemptCookie = "__Host-portr_login"
	CSRFHeader    = "X-CSRF-Token"

	sessionMaxAge = 7 * 24 * 60 * 60
)

// SetSessionCookies signs the browser in. The dashboard's own scripts read the
// second cookie and send it back in a header, which other sites cannot do.
func SetSessionCookies(c *fiber.Ctx, sessionToken string) {
	setCookie(c, SessionCookie, sessionToken, sessionMaxAge, true)
	setCookie(c, csrfCookie, CSRFToken(sessionToken), sessionMaxAge, false)
}

func ClearSessionCookies(c *fiber.Ctx) {
	setCookie(c, SessionCookie, "", 0, true)
	setCookie(c, csrfCookie, "", 0, false)
}

// EnsureCSRFCookie replaces a missing or outdated CSRF cookie on page loads.
func EnsureCSRFCookie(c *fiber.Ctx) {
	session := c.Cookies(SessionCookie)
	if session != "" && c.Cookies(csrfCookie) != CSRFToken(session) {
		setCookie(c, csrfCookie, CSRFToken(session), sessionMaxAge, false)
	}
}

// SetLoginAttempt ties an emailed sign-in code to this browser.
func SetLoginAttempt(c *fiber.Ctx, attempt string, lifetime time.Duration) {
	setCookie(c, attemptCookie, attempt, int(lifetime.Seconds()), true)
}

func LoginAttempt(c *fiber.Ctx) string {
	return c.Cookies(attemptCookie)
}

func ClearLoginAttempt(c *fiber.Ctx) {
	setCookie(c, attemptCookie, "", 0, true)
}

// NoPasswords refuses the password actions on hosted servers, where people sign
// in with a connected account.
func NoPasswords(c *fiber.Ctx) error {
	return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
		"code":     "passwords_disabled",
		"error":    noPasswordsMessage,
		"password": noPasswordsMessage, // where the sign-in form shows errors
	})
}

const noPasswordsMessage = "This server does not use passwords. Sign in with GitHub or Google"

func setCookie(c *fiber.Ctx, name, value string, maxAge int, httpOnly bool) {
	cookie := &fiber.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		HTTPOnly: httpOnly,
		Secure:   true,
		MaxAge:   maxAge,
		SameSite: "Lax",
	}
	if value == "" {
		cookie.MaxAge = 0
		cookie.Expires = fasthttp.CookieExpireDelete
	}
	c.Cookie(cookie)
}

// CSRFToken derives the token from the session, so it needs no storage and ends
// with it.
func CSRFToken(sessionToken string) string {
	mac := hmac.New(sha256.New, []byte(sessionToken))
	mac.Write([]byte("portr-csrf"))
	return hex.EncodeToString(mac.Sum(nil))
}

// RequireSameOrigin refuses changes that another site makes with a visitor's
// browser. With exact, only the configured address counts as the dashboard,
// for hosted servers. Command line clients send neither an Origin nor a session
// cookie.
func RequireSameOrigin(dashboardAddress string, exact bool) fiber.Handler {
	return func(c *fiber.Ctx) error {
		switch c.Method() {
		case fiber.MethodGet, fiber.MethodHead, fiber.MethodOptions:
			return c.Next()
		}

		origin := c.Get(fiber.HeaderOrigin)
		session := c.Cookies(SessionCookie)
		if (origin != "" || session != "") && !isDashboardOrigin(origin, dashboardAddress, c.Hostname(), exact) {
			return refuseRequest(c)
		}
		if session != "" && !hmac.Equal([]byte(c.Get(CSRFHeader)), []byte(CSRFToken(session))) {
			return refuseRequest(c)
		}
		return c.Next()
	}
}

// isDashboardOrigin, unless exact, also accepts the host the page was opened on, for servers
// that are reached at more addresses than the configured one.
func isDashboardOrigin(origin, dashboardAddress, host string, exact bool) bool {
	if exact || strings.EqualFold(origin, dashboardAddress) {
		return strings.EqualFold(origin, dashboardAddress)
	}
	parsed, err := url.Parse(origin)
	return err == nil && parsed.Host != "" && strings.EqualFold(parsed.Host, host)
}

func refuseRequest(c *fiber.Ctx) error {
	return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
		"error": "This request could not be verified. Reload the page and try again.",
	})
}

// SecurityHeaders limits what a page can load and stops other sites from
// showing the dashboard inside theirs. The Vite dev server needs scripts from
// its own address, so development gets a shorter policy. With billing, pages may
// also open Razorpay's payment window.
func SecurityHeaders(https, useVite, billing bool) fiber.Handler {
	policy := "frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'"
	if !useVite {
		policy += "; default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; font-src 'self' data:"
		if billing {
			policy += "; script-src 'self' https://checkout.razorpay.com; frame-src https://api.razorpay.com https://checkout.razorpay.com; connect-src 'self' https://api.razorpay.com https://lumberjack.razorpay.com"
		}
	}
	return func(c *fiber.Ctx) error {
		c.Set(fiber.HeaderContentSecurityPolicy, policy)
		c.Set(fiber.HeaderXFrameOptions, "DENY")
		c.Set(fiber.HeaderXContentTypeOptions, "nosniff")
		c.Set(fiber.HeaderReferrerPolicy, "strict-origin-when-cross-origin")
		if https {
			c.Set(fiber.HeaderStrictTransportSecurity, "max-age=31536000")
		}
		return c.Next()
	}
}
