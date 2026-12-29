package auth

import (
	"time"

	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
)

// maxEmailLength is the longest address that mail servers accept.
const maxEmailLength = 254

// loginLimit limits failed logins. An attempt counts from the start, so sending
// many at once does not get past the limit, and a successful login gives it back.
type loginLimit struct {
	perNetwork *ratelimit.Limiter
	// perAccountNetwork is the strict limit. It includes the network, so that
	// strangers cannot easily lock someone out of their own account.
	perAccountNetwork *ratelimit.Limiter
	perAccount        *ratelimit.Limiter
}

func newLoginLimit() *loginLimit {
	return &loginLimit{
		perNetwork:        ratelimit.New(ratelimit.Rule{Burst: 50, Every: 20 * time.Second}),
		perAccountNetwork: ratelimit.New(ratelimit.Rule{Burst: 10, Every: time.Minute}),
		perAccount:        ratelimit.New(ratelimit.Rule{Burst: 100, Every: 30 * time.Second}),
	}
}

func (l *loginLimit) start(network, email string) (time.Duration, bool) {
	if wait, ok := l.perNetwork.Take(network); !ok {
		return wait, false
	}
	if wait, ok := l.perAccountNetwork.Take(network + " " + email); !ok {
		// One locked account must not use up the limit of everyone around it.
		l.perNetwork.Return(network)
		return wait, false
	}
	return l.perAccount.Take(email)
}

func (l *loginLimit) succeeded(network, email string) {
	l.perNetwork.Return(network)
	l.perAccountNetwork.Reset(network + " " + email)
	l.perAccount.Return(email)
}
