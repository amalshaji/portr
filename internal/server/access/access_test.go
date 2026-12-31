package access

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/teamrules"
)

type fakeTunnels []Session

func (f fakeTunnels) LiveSessions() []Session { return f }

type fakeMembers struct {
	current map[uint]Member
	err     error
}

func (f fakeMembers) Members(context.Context, []uint) (map[uint]Member, error) {
	return f.current, f.err
}

func TestCloseRevokedClosesOnlyTCPTunnels(t *testing.T) {
	closed := make(chan string, 3)
	session := func(id, kind string, member uint) Session {
		return Session{ConnectionID: id, TeamUserID: member, SecretKey: "key", Type: kind, Close: func() { closed <- id }}
	}
	refused := errors.New("admins only")
	tunnels := fakeTunnels{session("member-http", "http", 1), session("member-tcp", "tcp", 1), session("admin-tcp", "tcp", 2)}
	members := fakeMembers{current: map[uint]Member{1: {SecretKey: "key", TCPRefused: refused}, 2: {SecretKey: "key"}}}
	if err := CloseRevoked(context.Background(), tunnels, members); err != nil {
		t.Fatal(err)
	}
	close(closed)
	if id := <-closed; id != "member-tcp" || len(closed) != 0 {
		t.Fatalf("closed %q and %d more", id, len(closed))
	}
}

func TestCloseRevoked(t *testing.T) {
	var mu sync.Mutex
	var closed []string
	session := func(id string, member uint, key string) Session {
		return Session{ConnectionID: id, TeamUserID: member, SecretKey: key, Close: func() {
			mu.Lock()
			defer mu.Unlock()
			closed = append(closed, id)
		}}
	}
	tunnels := fakeTunnels{
		session("current", 1, "key-1"),
		session("rotated", 2, "old-key"),
		session("removed", 3, "key-3"),
		session("refused", 4, "key-4"),
	}

	// A database outage must not take every tunnel down.
	if err := CloseRevoked(context.Background(), tunnels, fakeMembers{err: errors.New("down")}); err == nil || len(closed) != 0 {
		t.Fatalf("expected an error and no closed tunnels, got %v, %v", err, closed)
	}

	members := fakeMembers{current: map[uint]Member{1: {SecretKey: "key-1"}, 2: {SecretKey: "new-key"}, 4: {SecretKey: "key-4", Refused: errors.New("suspended")}}}
	if err := CloseRevoked(context.Background(), tunnels, members); err != nil {
		t.Fatalf("close revoked: %v", err)
	}
	slices.Sort(closed)
	if !slices.Equal(closed, []string{"refused", "removed", "rotated"}) {
		t.Fatalf("closed the wrong tunnels: %v", closed)
	}
}

func TestCloseRevokedClosesTheNewestTunnelsOverTheLimit(t *testing.T) {
	var mu sync.Mutex
	var closed []string
	start := time.Now()
	session := func(id string, member uint, kind string, minute int) Session {
		return Session{ConnectionID: id, TeamUserID: member, SecretKey: "key", Type: kind, OpenedAt: start.Add(time.Duration(minute) * time.Minute), Close: func() {
			mu.Lock()
			defer mu.Unlock()
			closed = append(closed, id)
		}}
	}
	solo := teamrules.Rules{Plan: models.PlanSolo, Limits: models.Plan{MaxHTTPTunnels: 2, MaxTCPTunnels: 1}}
	members := fakeMembers{current: map[uint]Member{
		1: {SecretKey: "key", TeamID: 1, Team: solo},
		2: {SecretKey: "key", TeamID: 1, Team: solo},
		3: {SecretKey: "key", TeamID: 2},
	}}
	tunnels := fakeTunnels{
		session("http-3", 1, "http", 3),
		session("http-1", 1, "http", 1),
		session("http-1", 1, "http", 4), // the second client of a pool
		session("http-2", 2, "http", 2),
		session("tcp-1", 2, "tcp", 5),
		session("tcp-2", 1, "tcp", 6),
		session("unlimited-1", 3, "tcp", 1),
		session("unlimited-2", 3, "tcp", 2),
	}
	if err := CloseRevoked(context.Background(), tunnels, members); err != nil {
		t.Fatal(err)
	}
	slices.Sort(closed)
	if !slices.Equal(closed, []string{"http-3", "tcp-2"}) {
		t.Fatalf("closed %v", closed)
	}
}
