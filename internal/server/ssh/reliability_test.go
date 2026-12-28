package sshd

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"

	serverdb "github.com/amalshaji/portr/internal/server/db"
	gossh "golang.org/x/crypto/ssh"
)

type fakeKeepAliveConn struct {
	silent bool
	closed chan struct{}
}

func (c *fakeKeepAliveConn) SendRequest(string, bool, []byte) (bool, []byte, error) {
	if c.silent {
		<-c.closed
	}
	return false, nil, nil
}

func (c *fakeKeepAliveConn) Close() error { close(c.closed); return nil }

func TestKeepAliveClosesOnlySilentClients(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	silent := &fakeKeepAliveConn{silent: true, closed: make(chan struct{})}
	alive := &fakeKeepAliveConn{closed: make(chan struct{})}
	go keepAlive(ctx, silent, 10*time.Millisecond, 100*time.Millisecond)
	go keepAlive(ctx, alive, 10*time.Millisecond, 100*time.Millisecond)

	select {
	case <-silent.closed:
	case <-time.After(time.Second):
		t.Fatal("silent client was never closed")
	}
	select {
	case <-alive.closed:
		t.Fatal("a client that answers was closed")
	case <-time.After(300 * time.Millisecond):
	}
}

func TestReconcileClosesOnlyConnectionsWithoutForward(t *testing.T) {
	server, database, ctx := newLeaseTestServer(t)
	if err := server.activateForward(ctx, "127.0.0.1", 20001); err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&serverdb.Connection{ID: "orphan", Type: "tcp", Status: "active"}).Error; err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"connection": "active", "orphan": "closed"} {
		server.ReconcileConnection(id)
		var stored serverdb.Connection
		if err := database.First(&stored, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		if stored.Status != want {
			t.Fatalf("%s: expected %q, got %q", id, want, stored.Status)
		}
	}
}

func TestLoginTimeoutEndsOnlyConnectionsThatNeverLogIn(t *testing.T) {
	server, _, _ := newLeaseTestServer(t)
	server.loginTimeout = 500 * time.Millisecond
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	sshServer := server.Build()
	go func() { _ = sshServer.Serve(listener) }()
	defer sshServer.Close()

	client, err := gossh.Dial("tcp", listener.Addr().String(), &gossh.ClientConfig{
		User:            "connection:secret",
		Auth:            []gossh.AuthMethod{gossh.Password("")},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	silent, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	if _, err := silent.Write([]byte("SSH-2.0-silent\r\n")); err != nil {
		t.Fatal(err)
	}
	_ = silent.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.Copy(io.Discard, silent); errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("a connection that never logged in stayed open")
	}
	if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
		t.Fatalf("the logged-in client was closed: %v", err)
	}
}

func TestShutdownDoesNotWaitForOpenTunnels(t *testing.T) {
	server, _, _ := newLeaseTestServer(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server.server = server.Build()
	go func() { _ = server.server.Serve(listener) }()

	client, err := gossh.Dial("tcp", listener.Addr().String(), &gossh.ClientConfig{
		User:            "connection:secret",
		Auth:            []gossh.AuthMethod{gossh.Password("")},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	// An answer proves the server finished its side of the login.
	if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown waited for the open tunnel: %v", err)
	}
	disconnected := make(chan struct{})
	go func() { _ = client.Wait(); close(disconnected) }()
	select {
	case <-disconnected:
	case <-time.After(time.Second):
		t.Fatal("client was not told to reconnect")
	}
}
