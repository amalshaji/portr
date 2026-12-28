package middleware

import (
	"net/netip"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// Shared address space, which some hosts use between their proxy and the server.
var sharedAddresses = netip.MustParsePrefix("100.64.0.0/10")

// ClientNetwork returns the public network a request comes from, or "" when it
// cannot be told apart from the proxy's own address. The header is only read
// when the request arrives from a local or private address, so nobody who
// reaches the server directly can choose their own network.
func ClientNetwork(c *fiber.Ctx, header string) string {
	peer, ok := netip.AddrFromSlice(c.Context().RemoteIP())
	if !ok {
		return ""
	}
	if !isInternal(peer) {
		return network(peer)
	}

	// Each proxy adds the address it saw to the end, so the last public address
	// is the one our own proxy reported.
	addresses := strings.Split(c.Get(header), ",")
	for i := len(addresses) - 1; i >= 0; i-- {
		addr, err := netip.ParseAddr(strings.TrimSpace(addresses[i]))
		if err != nil {
			return ""
		}
		if !isInternal(addr) {
			return network(addr)
		}
	}
	return ""
}

func isInternal(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsUnspecified() || sharedAddresses.Contains(addr)
}

// network groups IPv6 addresses by /64, because one connection usually gets a
// whole /64.
func network(addr netip.Addr) string {
	addr = addr.Unmap().WithZone("")
	if addr.Is4() {
		return addr.String()
	}
	prefix, _ := addr.Prefix(64)
	return prefix.String()
}
