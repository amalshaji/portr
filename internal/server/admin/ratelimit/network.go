package ratelimit

import (
	"net/netip"
	"strings"
)

// Shared address space, which some hosts use between their proxy and the server.
var sharedAddresses = netip.MustParsePrefix("100.64.0.0/10")

// Network returns the public network a request comes from, or "" when it cannot
// be told apart from the proxy's own address. The forwarded addresses are only
// used when the request arrives from a local or private address, so nobody who
// reaches the server directly can choose their own network.
func Network(peer netip.Addr, forwarded string) string {
	if !isInternal(peer) {
		return network(peer)
	}

	// Each proxy adds the address it saw to the end, so the last public address
	// is the one our own proxy reported.
	addresses := strings.Split(forwarded, ",")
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
