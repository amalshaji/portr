package ratelimit

import (
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	l := newWithClock(Rule{Burst: 2, Every: 10 * time.Second}, func() time.Time { return now })

	take := func(key string, want bool) time.Duration {
		t.Helper()
		wait, ok := l.Take(key)
		if ok != want {
			t.Fatalf("Take(%q) = %v, want %v", key, ok, want)
		}
		return wait
	}

	take("a", true)
	take("a", true)
	if wait := take("a", false); wait != 10*time.Second {
		t.Fatalf("wait = %v, want 10s", wait)
	}
	take("b", true)

	now = now.Add(10 * time.Second)
	take("a", true)
	take("a", false)

	l.Return("a")
	take("a", true)
	take("a", false)

	l.Reset("a")
	take("a", true)
	take("a", true)
	take("a", false)

	for range 5 {
		take("", true)
	}
}

func TestLimiterForgetsIdleKeys(t *testing.T) {
	now := time.Unix(1000, 0)
	l := newWithClock(Rule{Burst: 2, Every: 10 * time.Second}, func() time.Time { return now })
	l.Take("a")
	l.Take("b")

	now = now.Add(2 * time.Minute)
	l.Take("c")
	if len(l.buckets) != 1 {
		t.Fatalf("expected only the new key to be kept, got %d keys", len(l.buckets))
	}
}
