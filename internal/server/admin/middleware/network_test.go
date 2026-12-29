package middleware

import (
	"net"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/valyala/fasthttp"
)

func TestClientNetwork(t *testing.T) {
	for _, tt := range []struct{ name, peer, header, want string }{
		{"direct visitor", "203.0.113.1", "", "203.0.113.1"},
		{"direct visitor with a forged header", "203.0.113.1", "198.51.100.1", "203.0.113.1"},
		{"local proxy", "127.0.0.1", "203.0.113.1", "203.0.113.1"},
		{"private proxy", "172.18.0.2", "203.0.113.1", "203.0.113.1"},
		{"shared address proxy", "100.64.0.2", "203.0.113.1", "203.0.113.1"},
		{"proxy that appends to a forged header", "127.0.0.1", "198.51.100.1, 203.0.113.1", "203.0.113.1"},
		{"two local proxies", "127.0.0.1", "203.0.113.1, 10.0.0.3", "203.0.113.1"},
		{"proxy without the header", "127.0.0.1", "", ""},
		{"private visitor", "127.0.0.1", "192.168.1.5", ""},
		{"broken header", "127.0.0.1", "203.0.113.1, unknown", ""},
		{"IPv6", "::1", "2001:db8:1:2:3:4:5:6", "2001:db8:1:2::/64"},
		{"IPv4 in IPv6", "::ffff:127.0.0.1", "::ffff:203.0.113.1", "203.0.113.1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := fiber.New()
			ctx := &fasthttp.RequestCtx{}
			ctx.SetRemoteAddr(&net.TCPAddr{IP: net.ParseIP(tt.peer), Port: 1234})
			if tt.header != "" {
				ctx.Request.Header.Set("X-Forwarded-For", tt.header)
			}
			c := app.AcquireCtx(ctx)
			defer app.ReleaseCtx(c)
			if got := ClientNetwork(c, "X-Forwarded-For"); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
