package wstunnel

import (
	"context"
	"net"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/amalshaji/portr/internal/server/config"
	serverdb "github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/tunnel/wsproto"
	"github.com/hashicorp/yamux"
)

func httpSession(id, connectionID, subdomain string) *session {
	return &session{
		id:         id,
		connection: &serverdb.Connection{ID: connectionID, Type: "http", Subdomain: &subdomain},
		closed:     make(chan struct{}),
	}
}

func TestSlowDatabaseDoesNotBlockOtherTunnels(t *testing.T) {
	database := &blockingConnectionService{
		closedStarted: make(chan struct{}),
		releaseClosed: make(chan struct{}),
		activeCalled:  make(chan struct{}),
	}
	manager := New(&config.Config{}, database)
	leaving, staying := httpSession("a", "conn-a", "leaving"), httpSession("b", "conn-b", "staying")
	for _, sess := range []*session{leaving, staying} {
		if err := manager.registerSession(context.Background(), sess); err != nil {
			t.Fatal(err)
		}
	}

	unregistered := make(chan struct{})
	go func() { manager.unregisterSession(leaving); close(unregistered) }()
	<-database.closedStarted
	defer func() { close(database.releaseClosed); <-unregistered }()

	routed := make(chan bool, 1)
	go func() {
		_, err := manager.nextHTTPSession("staying")
		routed <- err == nil && manager.HasHTTPBackend("staying")
	}()
	select {
	case ok := <-routed:
		if !ok {
			t.Fatal("expected the other tunnel to stay routable")
		}
	case <-time.After(time.Second):
		t.Fatal("a stalled database write blocked an unrelated tunnel")
	}
	if manager.HasHTTPBackend("leaving") {
		t.Fatal("expected the closed tunnel to stop receiving visitors at once")
	}
}

func TestSubdomainIsNeverSharedByTwoConnections(t *testing.T) {
	tunnelService, _ := newTestService(t)
	manager := New(&config.Config{}, tunnelService)
	for _, id := range []string{"pool-1", "pool-2"} {
		if err := manager.registerSession(context.Background(), httpSession(id, "conn-a", "shared")); err != nil {
			t.Fatalf("pooled session %s: %v", id, err)
		}
	}
	if err := manager.registerSession(context.Background(), httpSession("other", "conn-b", "shared")); err == nil {
		t.Fatal("expected another connection to be refused")
	}
	if got := manager.HTTPBackendCount("shared"); got != 2 {
		t.Fatalf("expected the pool to keep its 2 sessions, got %d", got)
	}
}

func TestRoutingSkipsClosingSession(t *testing.T) {
	manager := New(&config.Config{}, nil)
	closing, healthy := httpSession("a", "conn", "pool"), httpSession("b", "conn", "pool")
	closing.closing = true
	manager.bySub["pool"] = []*session{closing, healthy}
	for range 3 {
		sess, err := manager.nextHTTPSession("pool")
		if err != nil || sess != healthy {
			t.Fatalf("expected the healthy session, got %v err=%v", sess, err)
		}
	}
}

func TestReconcileClosesOnlyConnectionsWithoutSession(t *testing.T) {
	tunnelService, database := newTestService(t)
	for _, id := range []string{"served", "orphan"} {
		if err := database.Create(&serverdb.Connection{ID: id, Type: "http", Status: "active"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	manager := New(&config.Config{}, tunnelService)
	if err := manager.registerSession(context.Background(), httpSession("s", "served", "served")); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"served": "active", "orphan": "closed"} {
		manager.ReconcileConnection(id)
		var stored serverdb.Connection
		if err := database.First(&stored, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		if stored.Status != want {
			t.Fatalf("%s: expected %q, got %q", id, want, stored.Status)
		}
	}
}

func watchedSession(t *testing.T) (*session, net.Conn) {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	sess := &session{closed: make(chan struct{}), traffic: newTrafficConn(serverConn)}
	mux, err := yamux.Server(sess.traffic, wsproto.MuxConfig(discardLogger))
	if err != nil {
		t.Fatal(err)
	}
	sess.mux = mux
	t.Cleanup(func() { _ = mux.Close(); _ = clientConn.Close() })
	return sess, clientConn
}

func TestWatchPeerEndsSilentSession(t *testing.T) {
	sess, _ := watchedSession(t)
	dead := make(chan struct{})
	go sess.watchPeer(10*time.Millisecond, 50*time.Millisecond, func() { close(dead) })
	select {
	case <-dead:
	case <-time.After(time.Second):
		t.Fatal("silent client was never detected")
	}
}

func TestWatchPeerKeepsQuietButAliveSession(t *testing.T) {
	sess, clientConn := watchedSession(t)
	client, err := yamux.Client(clientConn, wsproto.MuxConfig(discardLogger))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	var dead atomic.Bool
	go sess.watchPeer(20*time.Millisecond, 200*time.Millisecond, func() { dead.Store(true) })
	time.Sleep(600 * time.Millisecond)
	close(sess.closed)
	if dead.Load() {
		t.Fatal("a client answering pings was treated as dead")
	}
}

type flakyListener struct {
	net.Listener
	failures atomic.Int32
}

func (l *flakyListener) Accept() (net.Conn, error) {
	if l.failures.Add(-1) >= 0 {
		return nil, &net.OpError{Op: "accept", Err: syscall.EMFILE}
	}
	return l.Listener.Accept()
}

func TestTCPTunnelSurvivesTemporaryAcceptErrors(t *testing.T) {
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener := &flakyListener{Listener: inner}
	listener.failures.Store(3)
	sess, clientMux := newMuxSession(t)
	sess.connection = &serverdb.Connection{ID: "tcp"}
	stopped := make(chan struct{})
	go func() { New(&config.Config{}, nil).acceptTCP(sess, listener); close(stopped) }()

	visitor, err := net.Dial("tcp", inner.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer visitor.Close()
	accepted := make(chan error, 1)
	go func() { _, err := clientMux.AcceptStream(); accepted <- err }()
	select {
	case err := <-accepted:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tunnel stopped accepting visitors after a temporary error")
	}
	_ = inner.Close()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("accept loop did not stop after the listener closed")
	}
	close(sess.closed)
}
