// Package keylock serializes work per key without blocking unrelated keys.
package keylock

import (
	"hash/maphash"
	"sync"
)

const stripes = 256

// Locks is a fixed set of mutexes shared by all keys. Two keys can land on the
// same mutex, so never hold the lock of one key while taking another.
type Locks struct {
	seed maphash.Seed
	mus  [stripes]sync.Mutex
}

func New() *Locks {
	return &Locks{seed: maphash.MakeSeed()}
}

// Lock locks key and returns the function that unlocks it.
func (l *Locks) Lock(key string) func() {
	mu := &l.mus[maphash.String(l.seed, key)%stripes]
	mu.Lock()
	return mu.Unlock
}
