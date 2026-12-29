package wstunnel

import "github.com/amalshaji/portr/internal/server/access"

// LiveSessions lists the open tunnels with the credentials they started with.
func (m *Manager) LiveSessions() []access.Session {
	m.mu.RLock()
	defer m.mu.RUnlock()

	sessions := make([]access.Session, 0, len(m.sessions))
	for _, sess := range m.sessions {
		sessions = append(sessions, access.Session{
			TeamID:       uint(sess.connection.CreatedBy.TeamID),
			ConnectionID: sess.connection.ID,
			TeamUserID:   sess.connection.CreatedBy.ID,
			SecretKey:    sess.connection.CreatedBy.SecretKey,
			Type:         sess.connection.Type,
			OpenedAt:     sess.openedAt,
			Close: func() {
				sess.setEndReason("access revoked")
				sess.stopped.Store(true)
				m.unregisterSession(sess)
			},
		})
	}
	return sessions
}
