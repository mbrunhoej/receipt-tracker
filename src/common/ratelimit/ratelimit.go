// Package ratelimit limits how often, and how many at a time, a client can do something expensive.
//
// The counts are kept in memory, so each replica of a service has its own.
package ratelimit

import (
	"context"
	"crypto/sha256"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// maxKeys limits the memory a Limiter can use, however many addresses take part in an attack.
const maxKeys = 100_000

// Limiter allows each key a number of attempts within a time window, which starts at the first one.
type Limiter struct {
	limit  int
	window time.Duration

	mu sync.Mutex
	// The keys are hashed, because a client chooses some of them and they could be long.
	windows map[[sha256.Size]byte]*window
}

type window struct {
	used int
	ends time.Time
}

// New allows limit attempts per key in each window.
func New(limit int, length time.Duration) *Limiter {
	return &Limiter{limit: limit, window: length, windows: map[[sha256.Size]byte]*window{}}
}

// Take counts an attempt. If the key has none left, it returns false and how long to wait.
func (l *Limiter) Take(key string) (retryAfter time.Duration, ok bool) {
	hash := sha256.Sum256([]byte(key))
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	current := l.windows[hash]
	if current == nil || !now.Before(current.ends) {
		if current == nil && len(l.windows) >= maxKeys {
			l.makeRoom(now)
		}
		current = &window{ends: now.Add(l.window)}
		l.windows[hash] = current
	}
	if current.used >= l.limit {
		return current.ends.Sub(now), false
	}
	current.used++
	return 0, true
}

// Return gives back an attempt that should not have counted.
func (l *Limiter) Return(key string) {
	hash := sha256.Sum256([]byte(key))
	l.mu.Lock()
	defer l.mu.Unlock()
	if current := l.windows[hash]; current != nil && current.used > 0 {
		current.used--
	}
}

// Restart begins a new window for the key now, with one attempt used.
func (l *Limiter) Restart(key string) {
	hash := sha256.Sum256([]byte(key))
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.windows[hash] == nil && len(l.windows) >= maxKeys {
		l.makeRoom(now)
	}
	l.windows[hash] = &window{used: 1, ends: now.Add(l.window)}
}

// Used says whether the key has any attempts in its current window. It does not count one.
func (l *Limiter) Used(key string) bool {
	hash := sha256.Sum256([]byte(key))
	l.mu.Lock()
	defer l.mu.Unlock()
	current := l.windows[hash]
	return current != nil && current.used > 0 && time.Now().Before(current.ends)
}

// makeRoom removes the windows that have ended. If there are none, it removes some others, so that
// this slow step is not repeated for every new key.
func (l *Limiter) makeRoom(now time.Time) {
	for key, current := range l.windows {
		if !now.Before(current.ends) {
			delete(l.windows, key)
		}
	}
	for key := range l.windows {
		if len(l.windows) <= maxKeys*9/10 {
			return
		}
		delete(l.windows, key)
	}
}

// SetRetryAfter tells the client how many seconds to wait. Call it before writing the response.
func SetRetryAfter(w http.ResponseWriter, wait time.Duration) {
	seconds := int64((wait + time.Second - 1) / time.Second)
	w.Header().Set("Retry-After", strconv.FormatInt(max(seconds, 1), 10))
}

// Gate limits how many can do something at the same time.
type Gate chan struct{}

// NewGate lets size in at a time.
func NewGate(size int) Gate { return make(Gate, size) }

// Enter waits for a place, at most until the context ends. Call Leave after it returned nil.
func (g Gate) Enter(ctx context.Context) error {
	select {
	case g <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// EnterWithin is Enter with a limit on the wait.
func (g Gate) EnterWithin(ctx context.Context, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	return g.Enter(ctx)
}

// Leave gives the place to the next one.
func (g Gate) Leave() { <-g }
