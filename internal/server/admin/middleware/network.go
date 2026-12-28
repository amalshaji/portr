package middleware

import (
	"net/netip"

	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/gofiber/fiber/v2"
)

// ClientNetwork returns the public network a request comes from, see
// ratelimit.Network. header is where the reverse proxy puts the address.
func ClientNetwork(c *fiber.Ctx, header string) string {
	peer, ok := netip.AddrFromSlice(c.Context().RemoteIP())
	if !ok {
		return ""
	}
	return ratelimit.Network(peer, c.Get(header))
}
