package netutil

import (
	"sync"
	"time"

	"github.com/charmbracelet/log"
)

const limitLogInterval = time.Minute

// Limits caps how much each tunnel may have open at once. The zero maximum
// means no limit.
type Limits struct {
	what    string
	max     int
	mu      sync.Mutex
	tunnels map[string]*tunnelLimit
}

type tunnelLimit struct {
	open     int
	loggedAt time.Time
}

// NewLimits returns limits for what, which names the counted things in the log.
func NewLimits(what string, max int) *Limits {
	return &Limits{what: what, max: max, tunnels: make(map[string]*tunnelLimit)}
}

// Acquire takes a slot of the tunnel. It returns false when the tunnel is full.
// Otherwise the caller must call release once, when it is done.
func (l *Limits) Acquire(tunnel string) (release func(), ok bool) {
	if l.max <= 0 {
		return func() {}, true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	current := l.tunnels[tunnel]
	if current == nil {
		current = &tunnelLimit{}
		l.tunnels[tunnel] = current
	}
	if current.open >= l.max {
		if time.Since(current.loggedAt) >= limitLogInterval {
			current.loggedAt = time.Now()
			log.Warn("Tunnel is at its limit, refusing more", "tunnel", tunnel, "limit", l.max, "of", l.what)
		}
		return nil, false
	}
	current.open++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		current.open--
		// Keep it while the log interval runs, or a tunnel that keeps filling
		// up and emptying would log every time.
		if current.open == 0 && time.Since(current.loggedAt) >= limitLogInterval {
			delete(l.tunnels, tunnel)
		}
	}, true
}
