package wstunnel

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"github.com/amalshaji/portr/internal/server/config"
	"github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/server/teamrules"
)

type anyConnection struct{}

func (anyConnection) GetReservedConnectionById(context.Context, string) (*db.Connection, error) {
	return nil, errors.New("not used")
}
func (anyConnection) MarkConnectionAsActive(context.Context, string) error            { return nil }
func (anyConnection) MarkTCPConnectionAsActive(context.Context, string, uint32) error { return nil }
func (anyConnection) MarkConnectionAsClosed(context.Context, string) error            { return nil }

func limitedSession(teamID uint32, member uint, connectionID, id string, limit int) *session {
	subdomain := connectionID
	connection := &db.Connection{ID: connectionID, Type: "http", Subdomain: &subdomain, CreatedBy: db.TeamUser{ID: member, TeamID: teamID}}
	if limit > 0 {
		connection.Team = teamrules.Rules{Plan: models.PlanSolo, Limits: models.Plan{Name: "Solo", MaxHTTPTunnels: limit}}
	}
	return &session{id: id, connection: connection, closed: make(chan struct{}), ready: make(chan struct{})}
}

func TestTunnelsOpenedAtOnceStayWithinThePlan(t *testing.T) {
	manager := New(&config.Config{}, anyConnection{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	opened := map[string][]*session{}
	start := make(chan struct{})
	open := func(group string, sess *session) {
		wg.Go(func() {
			<-start
			err := manager.registerSession(context.Background(), sess)
			var refusal *teamrules.Refusal
			if err != nil {
				if !errors.As(err, &refusal) || refusal.Code != "tunnel_limit" {
					t.Errorf("%s: %v", group, err)
				}
				return
			}
			mu.Lock()
			opened[group] = append(opened[group], sess)
			mu.Unlock()
		})
	}
	for n := range 60 {
		// Four members of one team, each with a key of their own.
		open("limited", limitedSession(1, uint(n%4+1), fmt.Sprintf("a%d", n), fmt.Sprintf("sa%d", n), 3))
		open("other team", limitedSession(2, 9, fmt.Sprintf("b%d", n), fmt.Sprintf("sb%d", n), 20))
		open("self-hosted", limitedSession(3, 10, fmt.Sprintf("c%d", n), fmt.Sprintf("sc%d", n), 0))
	}
	close(start)
	wg.Wait()
	for group, want := range map[string]int{"limited": 3, "other team": 20, "self-hosted": 60} {
		if got := len(opened[group]); got != want {
			t.Errorf("%s: %d tunnels open, want %d", group, got, want)
		}
	}

	// Closing one makes room for one.
	manager.unregisterSession(opened["limited"][0])
	if err := manager.registerSession(context.Background(), limitedSession(1, 1, "next", "next", 3)); err != nil {
		t.Errorf("after closing one: %v", err)
	}
	if err := manager.registerSession(context.Background(), limitedSession(1, 1, "last", "last", 3)); err == nil {
		t.Error("a closed tunnel made room for two")
	}
}

func TestClientsOfATunnelAreLimited(t *testing.T) {
	manager := New(&config.Config{MaxClientsPerTunnel: 2}, anyConnection{})
	for n := range 3 {
		// The plan allows one tunnel, and the pool counts as one.
		err := manager.registerSession(context.Background(), limitedSession(1, 1, "shop", fmt.Sprint(n), 1))
		if (err == nil) != (n < 2) {
			t.Errorf("client %d: %v", n+1, err)
		}
	}
}

func TestReturningTCPClientsShareNoTunnel(t *testing.T) {
	// The database lets each of them in, as it does after several requests to
	// come back.
	manager := New(&config.Config{}, anyConnection{})
	var wg sync.WaitGroup
	start := make(chan struct{})
	for n := range 20 {
		sess := limitedSession(1, 1, "tcp", fmt.Sprint(n), 0)
		sess.connection.Type, sess.connection.Subdomain, sess.connection.Reconnecting = "tcp", nil, true
		wg.Go(func() {
			<-start
			_ = manager.registerSession(context.Background(), sess)
		})
	}
	most := 0
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	close(start)
	for done := false; !done; {
		select {
		case <-finished:
			done = true
		default:
		}
		most = max(most, len(manager.LiveSessions()))
	}
	if left := len(manager.LiveSessions()); most != 1 || left != 1 {
		t.Fatalf("%d ports were open at once, %d in the end", most, left)
	}
	manager.unregisterSession(manager.sessionsOf("tcp")[0])
}
