package tunneltransport

import (
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/client/tunnel"
	clientcfg "github.com/amalshaji/portr/internal/clientconfig"
	"github.com/amalshaji/portr/internal/constants"
)

type blockingSession struct {
	remotePort int
	done       chan struct{}
	closeOnce  sync.Once
}

func newBlockingSession(remotePort int) *blockingSession {
	return &blockingSession{remotePort: remotePort, done: make(chan struct{})}
}

func (s *blockingSession) Accept() (net.Conn, error) {
	<-s.done
	return nil, net.ErrClosed
}

func (s *blockingSession) RemotePort() int { return s.remotePort }
func (s *blockingSession) HealthCheck(time.Duration) error {
	return nil
}
func (s *blockingSession) Close() error {
	s.closeOnce.Do(func() { close(s.done) })
	return nil
}

func TestClientRunsAndShutsDownTransportSession(t *testing.T) {
	session := newBlockingSession(23456)
	client := New(clientcfg.ClientConfig{
		ConnectionID:        "conn-1",
		DisableTerminalLogs: true,
		TunnelUrl:           "example.test",
		Tunnel: clientcfg.Tunnel{
			Name: "demo",
			Type: constants.Tcp,
			Host: "127.0.0.1",
			Port: 3000,
		},
	}, nil, nil, nil)
	client.connect = func(ctx context.Context, cfg clientcfg.ClientConfig, connectionID string) (tunnelSession, error) {
		if connectionID != "conn-1" {
			t.Fatalf("unexpected connection ID %q", connectionID)
		}
		return session, nil
	}

	events := make(chan Event, 2)
	client.SetEventHandler(func(event Event) { events <- event })
	startDone := make(chan error, 1)
	go func() { startDone <- client.Start(context.Background()) }()

	select {
	case event := <-events:
		if event.Type != EventStarted {
			t.Fatalf("expected started event, got %q", event.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for transport startup")
	}
	if got := client.ConfigSnapshot().Tunnel.RemotePort; got != 23456 {
		t.Fatalf("expected remote port 23456, got %d", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := client.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown client: %v", err)
	}
	if err := <-startDone; err != nil {
		t.Fatalf("start returned an error during shutdown: %v", err)
	}
	select {
	case event := <-events:
		if event.Type != EventStopped {
			t.Fatalf("expected stopped event, got %q", event.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for stopped event")
	}
}

func TestClientSaysWhyAReconnectIsRefused(t *testing.T) {
	first, second := newBlockingSession(1), newBlockingSession(1)
	client := New(clientcfg.ClientConfig{
		ConnectionID:        "conn-1",
		DisableTerminalLogs: true,
		Tunnel:              clientcfg.Tunnel{Name: "demo", Type: constants.Tcp, Host: "127.0.0.1", Port: 3000},
	}, nil, nil, nil)
	attempts := 0
	client.connect = func(context.Context, clientcfg.ClientConfig, string) (tunnelSession, error) {
		attempts++
		switch attempts {
		case 1:
			return first, nil
		case 2, 3:
			return nil, &tunnel.RefusedError{Message: "The Solo plan allows 1 TCP tunnel at once"}
		default:
			return second, nil
		}
	}
	events := make(chan Event, 10)
	client.SetEventHandler(func(event Event) { events <- event })
	go func() { _ = client.Start(context.Background()) }()
	defer client.Shutdown(context.Background())

	next := func(want EventType, message string) {
		t.Helper()
		select {
		case event := <-events:
			if event.Type != want || !strings.Contains(event.Error, message) {
				t.Fatalf("got %s %q, want %s %q", event.Type, event.Error, want, message)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("no %s event", want)
		}
	}
	next(EventStarted, "")
	_ = first.Close()
	next(EventUnhealthy, "")
	// The same reason is not repeated for each attempt.
	next(EventUnhealthy, "The Solo plan allows 1 TCP tunnel at once")
	next(EventReconnected, "")
}
