package access

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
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
