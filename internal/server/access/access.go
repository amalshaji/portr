// Package access closes tunnels whose owner may no longer run them.
package access

import (
	"context"
	"sync"
	"time"

	"github.com/charmbracelet/log"
)

// CheckInterval bounds how long a tunnel outlives its owner's access.
const CheckInterval = 5 * time.Second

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
	// SecretKeys returns the current key of each listed member. Members who
	// have left their team are missing from the result.
	SecretKeys(ctx context.Context, teamUserIDs []uint) (map[uint]string, error)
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

// CloseRevoked closes the tunnels of removed members and of replaced keys. It
// closes nothing when it cannot read the current keys.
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
	keys, err := members.SecretKeys(ctx, ids)
	if err != nil {
		return err
	}

	// Closing writes to the database, so one slow close must not hold up the rest.
	var closing sync.WaitGroup
	defer closing.Wait()
	for _, session := range sessions {
		if key, ok := keys[session.TeamUserID]; ok && key == session.SecretKey {
			continue
		}
		log.Info("Closing tunnel, its owner no longer has access", "connection_id", session.ConnectionID)
		closing.Go(session.Close)
	}
	return nil
}
