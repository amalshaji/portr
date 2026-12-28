// Package netutil holds small helpers for the tunnel listeners.
package netutil

import "time"

const maxAcceptDelay = time.Second

// AcceptBackoff spaces out retries after a listener's Accept fails.
type AcceptBackoff struct {
	delay time.Duration
}

// Wait sleeps before the next retry. It returns false if done closes first.
func (b *AcceptBackoff) Wait(done <-chan struct{}) bool {
	b.delay = min(max(b.delay*2, 5*time.Millisecond), maxAcceptDelay)
	timer := time.NewTimer(b.delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-done:
		return false
	}
}

func (b *AcceptBackoff) Reset() { b.delay = 0 }
