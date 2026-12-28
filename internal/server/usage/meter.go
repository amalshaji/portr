// Package usage counts what tunnels carry and saves the counts.
package usage

import (
	"context"
	"net"
	"net/http"
	"slices"
	"sync/atomic"
	"time"
)

// Key says whose traffic a meter counts.
type Key struct {
	TeamID uint
	UserID uint
	// Address is the subdomain, or models.UsageTCP.
	Address string
}

// Meter counts the traffic of one key. A nil Meter counts nothing.
type Meter struct {
	tunnels int // guarded by Counter.mu

	requests atomic.Int64
	status   [4]atomic.Int64 // 2xx to 5xx
	failures atomic.Int64
	bytes    atomic.Int64
	times    [10]atomic.Int64
}

// timeLimits are the upper ends of the time ranges. The last range has none.
var timeLimits = []time.Duration{
	25 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond,
	800 * time.Millisecond, 1600 * time.Millisecond, 3200 * time.Millisecond, 6400 * time.Millisecond,
}

// Request counts a request whose answer this server does not see.
func (m *Meter) Request() {
	if m != nil {
		m.requests.Add(1)
	}
}

// CountBytes counts bytes that did not pass through Conn.
func (m *Meter) CountBytes(n int) {
	if m != nil {
		m.bytes.Add(int64(n))
	}
}

func (m *Meter) answered(status int, took time.Duration) {
	m.requests.Add(1)
	m.status[min(max(status/100, 2), 5)-2].Add(1)
	if status >= 500 {
		m.failures.Add(1)
	}
	if status == http.StatusSwitchingProtocols {
		return
	}
	slot := slices.IndexFunc(timeLimits, func(limit time.Duration) bool { return took <= limit })
	if slot < 0 {
		slot = len(timeLimits)
	}
	m.times[slot].Add(1)
}

// Conn counts the bytes that pass through a connection.
func (m *Meter) Conn(conn net.Conn) net.Conn {
	if m == nil {
		return conn
	}
	return &countedConn{Conn: conn, bytes: &m.bytes}
}

type countedConn struct {
	net.Conn
	bytes *atomic.Int64
}

func (c *countedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.bytes.Add(int64(n))
	return n, err
}

func (c *countedConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.bytes.Add(int64(n))
	return n, err
}

// CloseWrite keeps half-closing possible where the connection supports it.
func (c *countedConn) CloseWrite() error {
	if conn, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return conn.CloseWrite()
	}
	return net.ErrClosed
}

// Transport counts requests and their answers.
func (m *Meter) Transport(base http.RoundTripper) http.RoundTripper {
	if m == nil {
		return base
	}
	return &countedTransport{base: base, meter: m}
}

type countedTransport struct {
	base  http.RoundTripper
	meter *Meter
}

func (t *countedTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	started := time.Now()
	response, err := t.base.RoundTrip(request)
	if err != nil {
		t.meter.requests.Add(1)
		// A visitor who leaves early is not a failure of the tunnel.
		if request.Context().Err() != context.Canceled {
			t.meter.failures.Add(1)
		}
		return nil, err
	}
	t.meter.answered(response.StatusCode, time.Since(started))
	return response, nil
}
