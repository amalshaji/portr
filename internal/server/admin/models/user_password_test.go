package models

import (
	"testing"
	"time"
)

func TestCheckPasswordTakesSameTimeWithoutAccount(t *testing.T) {
	user := &User{}
	if err := user.SetPassword("password123"); err != nil {
		t.Fatal(err)
	}
	fastest := func(u *User) time.Duration {
		best := time.Hour
		for range 5 {
			start := time.Now()
			if u.CheckPassword("wrong") {
				t.Fatal("expected the password to be refused")
			}
			best = min(best, time.Since(start))
		}
		return best
	}

	want := fastest(user)
	for name, u := range map[string]*User{"no account": nil, "no password": {}} {
		if got := fastest(u); got < want/2 {
			t.Errorf("%s: took %v, a real account took %v", name, got, want)
		}
	}
}
