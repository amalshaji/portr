package server_test

import (
	"context"
	"net"
	"net/url"
	"sync"
	"testing"
	"time"

	adminmodels "github.com/amalshaji/portr/internal/server/admin/models"
	serverconfig "github.com/amalshaji/portr/internal/server/config"
	serverdb "github.com/amalshaji/portr/internal/server/db"
	"github.com/amalshaji/portr/internal/server/proxy"
	"github.com/amalshaji/portr/internal/server/service"
	sshd "github.com/amalshaji/portr/internal/server/ssh"
	"github.com/amalshaji/portr/internal/server/wstunnel"

	wstunnelclient "github.com/amalshaji/portr/internal/client/tunnel"
	"github.com/amalshaji/portr/internal/clientconfig"
	gossh "golang.org/x/crypto/ssh"
	"gorm.io/gorm"
)

// useOneConnection suits tests in which a tunnel and the test use the database
// at the same time. Connections to the shared in-memory database fail at once on
// a table that another one uses, instead of waiting as they do on a file.
func useOneConnection(t *testing.T, db *gorm.DB) {
	t.Helper()
	pool, err := db.DB()
	if err != nil {
		t.Fatalf("get database pool: %v", err)
	}
	pool.SetMaxOpenConns(1)
}

func newReuseTest(t *testing.T, connectionType string, subdomain *string) (*gorm.DB, *adminmodels.Connection, string) {
	t.Helper()
	db, cleanup := NewTestDB(t)
	useOneConnection(t, db)
	t.Cleanup(cleanup)
	_, member := CreateTeamAndTeamUser(t, db, "Acme", CreateTestUser(t, db, "dev@example.com", false), adminmodels.RoleAdmin)
	reserved := adminmodels.NewConnection(connectionType, subdomain, member)
	if err := db.Create(reserved).Error; err != nil {
		t.Fatalf("create connection: %v", err)
	}
	return db, reserved, member.SecretKey
}

func newReuseDialer(t *testing.T, manager *wstunnel.Manager, secretKey, connectionID string) func() (*wstunnelclient.Session, error) {
	t.Helper()
	server := newWSTunnelHTTPProxy(t, manager, "")
	t.Cleanup(server.Close)
	address, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse server url: %v", err)
	}
	return func() (*wstunnelclient.Session, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return wstunnelclient.Connect(ctx, clientconfig.ClientConfig{
			WsUrl: address.Host, TunnelUrl: address.Host, SecretKey: secretKey, UseLocalHost: true,
		}, connectionID)
	}
}

func connectionStatus(t *testing.T, db *gorm.DB, id string) string {
	t.Helper()
	var stored adminmodels.Connection
	if err := db.First(&stored, "id = ?", id).Error; err != nil {
		t.Fatalf("load connection: %v", err)
	}
	return stored.Status
}

func TestTCPRequestOpensOnePortOverWebSocket(t *testing.T) {
	db, reserved, secretKey := newReuseTest(t, adminmodels.ConnectionTypeTCP, nil)
	manager := wstunnel.New(&serverconfig.Config{}, service.New(&serverdb.Db{Conn: db}))
	connect := newReuseDialer(t, manager, secretKey, reserved.ID)

	var (
		mu       sync.Mutex
		sessions []*wstunnelclient.Session
		dialing  sync.WaitGroup
	)
	for range 10 {
		dialing.Go(func() {
			if session, err := connect(); err == nil {
				mu.Lock()
				defer mu.Unlock()
				sessions = append(sessions, session)
			}
		})
	}
	dialing.Wait()
	if len(sessions) != 1 || len(manager.LiveSessions()) != 1 {
		t.Fatalf("expected one tunnel, clients opened %d and the server has %d", len(sessions), len(manager.LiveSessions()))
	}

	_ = sessions[0].Close()
	waitFor(t, "the connection to close", func() bool { return connectionStatus(t, db, reserved.ID) == adminmodels.ConnectionStatusClosed })
	if session, err := connect(); err == nil {
		_ = session.Close()
		t.Fatal("a finished tcp request opened another tunnel")
	}
}

func TestTCPRequestOpensOnePortOverSSH(t *testing.T) {
	db, reserved, secretKey := newReuseTest(t, adminmodels.ConnectionTypeTCP, nil)
	server := sshd.New(&serverconfig.SshConfig{}, proxy.New(&serverconfig.Config{}), service.New(&serverdb.Db{Conn: db})).Build()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	connect := func() (*gossh.Client, error) {
		return gossh.Dial("tcp", listener.Addr().String(), &gossh.ClientConfig{
			User:            reserved.ID + ":" + secretKey,
			Auth:            []gossh.AuthMethod{gossh.Password("")},
			HostKeyCallback: gossh.InsecureIgnoreHostKey(),
			Timeout:         5 * time.Second,
		})
	}
	// Both log in before either opens its port.
	first, err := connect()
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer first.Close()
	second, err := connect()
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer second.Close()

	if _, err := first.Listen("tcp", "127.0.0.1:0"); err != nil {
		t.Fatalf("open port: %v", err)
	}
	if _, err := second.Listen("tcp", "127.0.0.1:0"); err == nil {
		t.Fatal("one request opened two ports")
	}
	_ = first.Close()
	waitFor(t, "the connection to close", func() bool { return connectionStatus(t, db, reserved.ID) == adminmodels.ConnectionStatusClosed })
	if _, err := second.Listen("tcp", "127.0.0.1:0"); err == nil {
		t.Fatal("a finished request opened a port from an older login")
	}
	if client, err := connect(); err == nil {
		_ = client.Close()
		t.Fatal("a finished request logged in again")
	}
}

func TestHTTPPoolReconnectsWithTheSameRequest(t *testing.T) {
	subdomain := "shop"
	db, reserved, secretKey := newReuseTest(t, adminmodels.ConnectionTypeHTTP, &subdomain)
	manager := wstunnel.New(&serverconfig.Config{}, service.New(&serverdb.Db{Conn: db}))
	connect := newReuseDialer(t, manager, secretKey, reserved.ID)

	for round := range 2 {
		var pool []*wstunnelclient.Session
		for range 2 {
			session, err := connect()
			if err != nil {
				t.Fatalf("round %d: connect: %v", round, err)
			}
			pool = append(pool, session)
		}
		if count := manager.HTTPBackendCount(subdomain); count != 2 {
			t.Fatalf("round %d: expected 2 pooled sessions, got %d", round, count)
		}
		for _, session := range pool {
			_ = session.Close()
		}
		waitFor(t, "the pool to close", func() bool { return connectionStatus(t, db, reserved.ID) == adminmodels.ConnectionStatusClosed })
	}
}
