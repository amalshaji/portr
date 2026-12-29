// Package access closes tunnels whose owner may no longer run them.
package access

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/charmbracelet/log"
)

// CheckInterval bounds how long a tunnel outlives its owner's access.
const CheckInterval = 5 * time.Second

var errNoAccess = errors.New("its owner no longer has access")

// Session is a live tunnel and the credentials it was opened with.
type Session struct {
	ConnectionID string
	TeamUserID   uint
	SecretKey    string
	Close        func()
}

type Tunnels interface {
	LiveSessions() []Session
}

type Members interface {
	// Members returns the listed members as they are now. Those who have left
	// their team are missing from the result.
	Members(ctx context.Context, teamUserIDs []uint) (map[uint]Member, error)
}

type Member struct {
	SecretKey string
	// Refused is why the member's team may not run tunnels, or nil.
	Refused error
}

// Watch checks live tunnels until ctx ends. It polls the database because the
// dashboard, where access changes, may run as a separate process.
func Watch(ctx context.Context, tunnels Tunnels, members Members, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			checkCtx, cancel := context.WithTimeout(ctx, interval)
			if err := CloseRevoked(checkCtx, tunnels, members); err != nil && ctx.Err() == nil {
				log.Error("Failed to check access of live tunnels", "error", err)
			}
			cancel()
		}
	}
}

// CloseRevoked closes the tunnels of removed members, of replaced keys and of
// teams that may no longer run any. It closes nothing when it cannot read the
// current state.
func CloseRevoked(ctx context.Context, tunnels Tunnels, members Members) error {
	sessions := tunnels.LiveSessions()
	if len(sessions) == 0 {
		return nil
	}

	seen := make(map[uint]bool, len(sessions))
	ids := make([]uint, 0, len(sessions))
	for _, session := range sessions {
		if !seen[session.TeamUserID] {
			seen[session.TeamUserID] = true
			ids = append(ids, session.TeamUserID)
		}
	}
	current, err := members.Members(ctx, ids)
	if err != nil {
		return err
	}

	// Closing writes to the database, so one slow close must not hold up the rest.
	var closing sync.WaitGroup
	defer closing.Wait()
	for _, session := range sessions {
		member, ok := current[session.TeamUserID]
		reason := member.Refused
		if !ok || member.SecretKey != session.SecretKey {
			reason = errNoAccess
		}
		if reason == nil {
			continue
		}
		log.Info("Closing tunnel", "connection_id", session.ConnectionID, "reason", reason)
		closing.Go(session.Close)
	}
	return nil
}
