package db

import "testing"

func TestOpenPostgresLimitsConnections(t *testing.T) {
	// Opening is lazy, so no database is needed.
	conn, err := openPostgres("postgres://user:pass@localhost:5432/portr")
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	defer func() { _ = conn.Close() }()

	if got := conn.Stats().MaxOpenConnections; got != maxPostgresConns {
		t.Fatalf("expected at most %d open connections, got %d", maxPostgresConns, got)
	}
}
