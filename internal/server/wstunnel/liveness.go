package wstunnel

import (
	"net"
	"sync/atomic"
	"time"
)

// A client whose network disappeared keeps its subdomain claimed until the
// server notices, and it cannot reconnect in the meantime. TCP keepalive takes
// over two minutes, longer than clients retry by default, and behind a reverse
// proxy it only covers the hop to the proxy.
const (
	peerPingInterval = time.Second
	peerDeadAfter    = 45 * time.Second

	// peerQuietAfter is when a client gets no more requests until something
	// arrives from it. The pings above keep every reachable client below this.
	peerQuietAfter = 2500 * time.Millisecond
)

// trafficConn records when bytes last arrived. Any traffic proves the client is
// alive, so a ping stuck behind a large transfer does not end the tunnel.
type trafficConn struct {
	net.Conn
	// lastRead counts from opened, so a change of the system clock cannot make
	// every client look silent at once.
	opened   time.Time
	lastRead atomic.Int64
}

func newTrafficConn(conn net.Conn) *trafficConn {
	return &trafficConn{Conn: conn, opened: time.Now()}
}

func (c *trafficConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.lastRead.Store(int64(time.Since(c.opened)))
	}
	return n, err
}

func (c *trafficConn) idle() time.Duration {
	return time.Since(c.opened) - time.Duration(c.lastRead.Load())
}

// isQuiet reports whether nothing has arrived from the client for a while.
// Protocol v1 has no server ping, so its clients never count as quiet.
func (s *session) isQuiet() bool {
	return s.mux != nil && s.traffic.idle() >= peerQuietAfter
}

// watchPeer pings a quiet client and calls onDead once nothing has arrived for
// deadAfter. Protocol v1 has no server ping, so only v2 sessions use it.
func (s *session) watchPeer(interval, deadAfter time.Duration, onDead func()) {
	var pinging atomic.Bool
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
		case <-s.closed:
			return
		}
		idle := s.traffic.idle()
		if idle >= deadAfter {
			s.setEndReason("client stopped responding")
			onDead()
			return
		}
		if idle >= interval && pinging.CompareAndSwap(false, true) {
			// The reply counts as traffic; a missing one shows up as idle time.
			go func() {
				defer pinging.Store(false)
				_, _ = s.mux.Ping()
			}()
		}
	}
}
