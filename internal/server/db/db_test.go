package db

import "testing"

func TestOpenPostgresLimitsConnections(t *testing.T) {
	// Opening is lazy, so no database is needed.
	conn, err := openPostgres("postgres://user:pass@localhost:5432/portr", 7)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	defer func() { _ = conn.Close() }()

	if got := conn.Stats().MaxOpenConnections; got != 7 {
		t.Fatalf("expected at most 7 open connections, got %d", got)
	}
}
