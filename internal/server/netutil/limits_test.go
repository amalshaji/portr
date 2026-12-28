package netutil

import (
	"bytes"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/log"
)

func TestLimitsCountEachTunnelSeparately(t *testing.T) {
	limits := NewLimits("things", 1)
	release, ok := limits.Acquire("a")
	if !ok {
		t.Fatal("first slot refused")
	}
	if _, ok := limits.Acquire("a"); ok {
		t.Fatal("tunnel went over its limit")
	}
	releaseB, ok := limits.Acquire("b")
	if !ok {
		t.Fatal("a full tunnel blocked another one")
	}
	release()
	releaseB()
	if release, ok = limits.Acquire("a"); !ok {
		t.Fatal("released slot was not reused")
	}
	release()
}

func TestLimitsOffByDefault(t *testing.T) {
	limits := NewLimits("things", 0)
	for range 1000 {
		if _, ok := limits.Acquire("a"); !ok {
			t.Fatal("refused without a limit")
		}
	}
}

func TestLimitsStayExactUnderLoadAndForgetIdleTunnels(t *testing.T) {
	limits := NewLimits("things", 50)
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			for range 200 {
				release, ok := limits.Acquire("a")
				if !ok {
					t.Error("refused below the limit")
					return
				}
				release()
			}
		})
	}
	wg.Wait()
	if len(limits.tunnels) != 0 {
		t.Fatalf("%d idle tunnels kept", len(limits.tunnels))
	}
}

func TestLimitsLogOncePerInterval(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	limits := NewLimits("things", 1)
	for range 5 {
		release, _ := limits.Acquire("a")
		for range 20 {
			limits.Acquire("a")
		}
		release()
	}
	if lines := strings.Count(out.String(), "\n"); lines != 1 {
		t.Fatalf("logged %d lines, want 1: %s", lines, out.String())
	}
}
