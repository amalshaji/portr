package db

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	config "github.com/amalshaji/portr/internal/clientconfig"
)

// New exits the process on failure, so a client that loses the race to set up
// the shared database fails this test.
func TestClientsStartedTogetherShareTheDatabase(t *testing.T) {
	for range 5 {
		home := t.TempDir()
		t.Setenv("HOME", home)
		if err := os.Mkdir(filepath.Join(home, ".portr"), 0o755); err != nil {
			t.Fatal(err)
		}
		var clients sync.WaitGroup
		for range 8 {
			clients.Go(func() {
				conn, err := New(&config.Config{}).Conn.DB()
				if err != nil {
					t.Error(err)
					return
				}
				_ = conn.Close()
			})
		}
		clients.Wait()
	}
}
