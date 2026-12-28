package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthcheck(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	req := httptest.NewRequest("GET", "/api/v1/healthcheck", nil)
	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", resp.StatusCode)
	}

	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}

	status, ok := body["status"]
	if !ok {
		t.Fatalf("response missing 'status' field: %v", body)
	}

	if status != "ok" {
		t.Fatalf("expected status 'ok', got %q", status)
	}
}

func TestVersion(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()

	srv := NewTestServer(t, db)

	req := httptest.NewRequest("GET", "/api/v1/version", nil)
	resp := DoRequest(t, srv, req)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", resp.StatusCode)
	}

	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}

	if body["version"] != "1.0.0" {
		t.Fatalf("expected version '1.0.0', got %q", body["version"])
	}
}

func TestReadinessFollowsDatabase(t *testing.T) {
	db, cleanup := NewTestDB(t)
	defer cleanup()
	srv := NewTestServer(t, db)

	check := func(path string, want int) {
		t.Helper()
		resp := DoRequest(t, srv, httptest.NewRequest("GET", path, nil))
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s: expected status %d, got %d", path, want, resp.StatusCode)
		}
	}

	check("/api/v1/readiness", http.StatusOK)
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	check("/api/v1/readiness", http.StatusServiceUnavailable)
	check("/api/v1/healthcheck", http.StatusOK)
}
