// Package localguard keeps the HTTP servers that the client opens on its
// computer for local programs and for their own pages.
package localguard

import (
	"net"
	"net/netip"
	"net/url"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// New refuses requests that a browser sends for another website, and requests
// for a name that isn't known to be local. host is the configured address.
func New(host string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if !isLocalName(hostname(string(c.Request().Host())), host) {
			return refuse(c, "open this address with localhost or an IP address")
		}
		if !isOwnRequest(c) {
			return refuse(c, "requests from other websites are not allowed")
		}
		return c.Next()
	}
}

func refuse(c *fiber.Ctx, message string) error {
	return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"message": message})
}

func hostname(hostport string) string {
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		return host
	}
	return strings.Trim(hostport, "[]")
}

// isLocalName accepts IP addresses and names that nobody can register on the
// internet, such as localhost, a container's name or host.docker.internal.
func isLocalName(name, configured string) bool {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	if _, err := netip.ParseAddr(name); err == nil {
		return true
	}
	return name != "" && (!strings.Contains(name, ".") ||
		strings.HasSuffix(name, ".localhost") ||
		strings.HasSuffix(name, ".internal") ||
		strings.EqualFold(name, configured))
}

// isOwnRequest reports whether a request comes from a program, from the
// server's own pages, or from someone who opens a page.
func isOwnRequest(c *fiber.Ctx) bool {
	switch c.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "":
		// Programs, and browsers on plain HTTP addresses other than localhost.
		origin := c.Get(fiber.HeaderOrigin)
		if origin == "" {
			return true
		}
		parsed, err := url.Parse(origin)
		return err == nil && strings.EqualFold(parsed.Host, string(c.Request().Host()))
	}
	// A link on another website may open a page, but not call the API.
	return c.Method() == fiber.MethodGet && !strings.HasPrefix(strings.ToLower(c.Path()), "/api/") &&
		c.Get("Sec-Fetch-Mode") == "navigate" && c.Get("Sec-Fetch-Dest") == "document"
}
