package tunneltransport

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

// net/http reads again after its background read has seen the visitor leave.
func TestDeadlineConnKeepsReturningReadError(t *testing.T) {
	visitor, tunnel := net.Pipe()
	conn := newDeadlineConn(tunnel)
	defer conn.Close()
	go func() {
		_, _ = visitor.Write([]byte("hi"))
		_ = visitor.Close()
	}()

	if got, err := io.ReadAll(conn); err != nil || string(got) != "hi" {
		t.Fatalf("read %q, error %v", got, err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := conn.Read(make([]byte, 1))
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("second read error = %v, want EOF", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a read after the end of the stream blocks forever")
	}
}
