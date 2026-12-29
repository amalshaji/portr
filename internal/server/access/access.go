// Package access closes tunnels whose owner may no longer run them.
package access

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/amalshaji/portr/internal/constants"
	"github.com/amalshaji/portr/internal/server/teamrules"
	"github.com/charmbracelet/log"
)

// CheckInterval bounds how long a tunnel outlives its owner's access.
const CheckInterval = 5 * time.Second

var errNoAccess = errors.New("its owner no longer has access")

// Session is a live tunnel and the credentials it was opened with.
type Session struct {
	ConnectionID string
	TeamID       uint
	TeamUserID   uint
	SecretKey    string
	Type         string
	OpenedAt     time.Time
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
	TeamID    uint
	// Team is what applies to the member's team. It is empty on self-hosted
	// servers.
	Team teamrules.Rules
	// Refused is why the member's team may not run tunnels, or nil.
	Refused error
	// TCPRefused is why the member may not open TCP tunnels, or nil.
	TCPRefused error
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

// CloseRevoked closes the tunnels of removed members, of replaced keys, of
// teams that may no longer run any, the TCP tunnels of members who may no longer
// open them, and the newest ones of teams that have more than their plan allows,
// for example after a move to a smaller plan. It closes nothing when it cannot
// read the current state.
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
	slices.SortFunc(sessions, func(a, b Session) int { return a.OpenedAt.Compare(b.OpenedAt) })
	type group struct {
		teamID uint
		kind   string
	}
	open := make(map[group]map[string]bool)
	for _, session := range sessions {
		member, ok := current[session.TeamUserID]
		reason := member.Refused
		if reason == nil && session.Type == string(constants.Tcp) {
			reason = member.TCPRefused
		}
		if !ok || member.SecretKey != session.SecretKey {
			reason = errNoAccess
		}
		if reason == nil {
			// The clients of a pool share one connection and count once.
			key := group{member.TeamID, session.Type}
			if open[key] == nil {
				open[key] = make(map[string]bool)
			}
			if !open[key][session.ConnectionID] {
				reason = member.Team.RefuseTunnel(session.Type, len(open[key]))
			}
			if reason == nil {
				open[key][session.ConnectionID] = true
				continue
			}
		}
		log.Info("Closing tunnel", "connection_id", session.ConnectionID, "reason", reason)
		closing.Go(session.Close)
	}
	return nil
}
