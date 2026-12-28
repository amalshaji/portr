package sshd

import (
	"context"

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
			Close:        func() { _ = conn.Close() },
		})
		return true
	})
	return sessions
}
