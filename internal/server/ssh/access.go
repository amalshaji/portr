package sshd

import (
	"context"
	"time"

	"github.com/amalshaji/portr/internal/server/access"
	"github.com/amalshaji/portr/internal/server/db"
	"github.com/gliderlabs/ssh"
	gossh "golang.org/x/crypto/ssh"
)

// trackSession remembers a signed-in client until it disconnects.
func (s *SshServer) trackSession(ctx ssh.Context, connection *db.Connection) {
	s.sessions.Store(ctx, connection)
	context.AfterFunc(ctx, func() { s.sessions.Delete(ctx) })
}

// LiveSessions lists the connected clients with the credentials they used.
func (s *SshServer) LiveSessions() []access.Session {
	var sessions []access.Session
	s.sessions.Range(func(key, value any) bool {
		// The connection is missing until the handshake completes.
		conn, ok := key.(ssh.Context).Value(ssh.ContextKeyConn).(*gossh.ServerConn)
		if !ok {
			return true
		}
		connection := value.(*db.Connection)
		sessions = append(sessions, access.Session{
			TeamID:       uint(connection.CreatedBy.TeamID),
			ConnectionID: connection.ID,
			TeamUserID:   connection.CreatedBy.ID,
			SecretKey:    connection.CreatedBy.SecretKey,
			Type:         connection.Type,
			Close: func() {
				key.(ssh.Context).SetValue(stoppedContextKey{}, true)
				_ = conn.Close()
			},
		})
		return true
	})
	return sessions
}

// lostSessionTimeout bounds the wait for the end of a lost client's tunnel.
const lostSessionTimeout = 5 * time.Second

// closeLostSessions ends what is left of a tunnel whose client came back, and
// waits until its forward is gone. The server can take a while to notice that a
// client is gone.
func (s *SshServer) closeLostSessions(current ssh.Context, connectionID string) {
	s.sessions.Range(func(key, value any) bool {
		ctx := key.(ssh.Context)
		if ctx == current || value.(*db.Connection).ID != connectionID {
			return true
		}
		if conn, ok := ctx.Value(ssh.ContextKeyConn).(*gossh.ServerConn); ok {
			_ = conn.Close()
		}
		return true
	})
	deadline := time.Now().Add(lostSessionTimeout)
	for len(s.leases(connectionID)) > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
}
