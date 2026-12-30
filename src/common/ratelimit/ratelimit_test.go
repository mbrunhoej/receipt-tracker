package ratelimit

import (
	"context"
	"errors"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const limit = 3

// use takes everything the key has and fails the test unless that is exactly want attempts.
func use(t *testing.T, l *Limiter, key string, want int) {
	t.Helper()
	for i := range want {
		if _, ok := l.Take(key); !ok {
			t.Fatalf("attempt %d of %q was refused, want %d allowed", i+1, key, want)
		}
	}
	assertRefused(t, l, key)
}

func assertRefused(t *testing.T, l *Limiter, key string) {
	t.Helper()
	if _, ok := l.Take(key); ok {
		t.Fatalf("an attempt of %q over the limit was allowed", key)
	}
}

// TC9
func TestLimit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		l := New(limit, time.Hour)
		for i := range limit {
			if wait, ok := l.Take("a"); !ok || wait != 0 {
				t.Fatalf("attempt %d: wait = %v, ok = %t", i+1, wait, ok)
			}
		}
		if wait, ok := l.Take("a"); ok || wait != time.Hour {
			t.Errorf("over the limit: wait = %v, ok = %t, want an hour and false", wait, ok)
		}
		time.Sleep(20 * time.Minute)
		if wait, ok := l.Take("a"); ok || wait != 40*time.Minute {
			t.Errorf("later: wait = %v, ok = %t, want 40 minutes and false", wait, ok)
		}
		use(t, l, "b", limit)
	})
}

// TC10
func TestWindowEnds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		l := New(limit, time.Hour)
		use(t, l, "a", limit)
		time.Sleep(time.Hour - 1)
		assertRefused(t, l, "a") // Must not extend the window.
		time.Sleep(1)
		use(t, l, "a", limit)
	})
}

// TC11
func TestReturn(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		l := New(limit, time.Hour)
		use(t, l, "a", limit)
		l.Return("a")
		use(t, l, "a", 1)

		for range 2 * limit {
			l.Return("unknown")
			l.Return("a")
		}
		use(t, l, "unknown", limit)
		use(t, l, "a", limit)

		time.Sleep(time.Hour)
		for range 2 * limit {
			l.Return("a")
		}
		use(t, l, "a", limit)
	})
}

// TC12
func TestConcurrentTakes(t *testing.T) {
	t.Parallel()
	l := New(50, time.Hour)
	var allowed atomic.Int32
	var group sync.WaitGroup
	for range 500 {
		group.Go(func() {
			if _, ok := l.Take("a"); ok {
				allowed.Add(1)
			}
		})
	}
	group.Wait()
	if got := allowed.Load(); got != 50 {
		t.Errorf("allowed = %d, want 50", got)
	}
}

// TC13
func TestKeysAreBounded(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		l := New(limit, time.Hour)
		largest := 0
		for i := range maxKeys + maxKeys/5 {
			l.Take(strconv.Itoa(i))
			largest = max(largest, len(l.windows))
		}
		if largest > maxKeys || len(l.windows) < maxKeys/2 {
			t.Errorf("stored keys: at most %d, now %d, want at most %d and most of them kept",
				largest, len(l.windows), maxKeys)
		}

		// Windows that have ended go first, and all of them.
		for i := len(l.windows); i < maxKeys; i++ {
			l.Take("filler" + strconv.Itoa(i))
		}
		time.Sleep(time.Hour)
		l.Take("new")
		if len(l.windows) != 1 {
			t.Errorf("stored keys = %d after all windows ended, want 1", len(l.windows))
		}
	})
}

func TestSetRetryAfter(t *testing.T) {
	t.Parallel()
	for wait, want := range map[time.Duration]string{
		0: "1", 1: "1", time.Second: "1", time.Second + 1: "2", time.Hour: "3600",
	} {
		response := httptest.NewRecorder()
		SetRetryAfter(response, wait)
		if got := response.Header().Get("Retry-After"); got != want {
			t.Errorf("Retry-After for %v = %q, want %q", wait, got, want)
		}
	}
}

// TC14
func TestGate(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		gate := NewGate(2)
		for range 2 {
			if err := gate.Enter(t.Context()); err != nil {
				t.Fatal(err)
			}
		}

		start := time.Now()
		if err := gate.EnterWithin(t.Context(), 3*time.Second); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want %v", err, context.DeadlineExceeded)
		}
		if waited := time.Since(start); waited != 3*time.Second {
			t.Errorf("waited %v, want 3s", waited)
		}

		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan error, 1)
		go func() { result <- gate.Enter(ctx) }()
		synctest.Wait()
		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v, want %v", err, context.Canceled)
		}

		// Those that gave up have not used the place that comes free now.
		go func() { result <- gate.Enter(t.Context()) }()
		synctest.Wait()
		gate.Leave()
		if err := <-result; err != nil {
			t.Errorf("after Leave: %v", err)
		}
		if err := gate.EnterWithin(t.Context(), time.Second); err == nil {
			t.Error("a third one was let in")
		}
	})
}

// TC89, TC95
func TestUsed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		l := New(limit, time.Hour)
		assertUsed := func(want bool) {
			t.Helper()
			if got := l.Used("a"); got != want {
				t.Errorf("used = %t, want %t", got, want)
			}
		}
		assertUsed(false)
		l.Take("b")
		assertUsed(false)
		l.Take("a")
		for range 2 * limit {
			assertUsed(true) // Asking must not count as an attempt.
		}
		use(t, l, "a", limit-1)
		time.Sleep(time.Hour - 1)
		assertUsed(true)
		time.Sleep(1)
		assertUsed(false)
		l.Take("a")
		l.Return("a")
		assertUsed(false)
	})
}

// TC96
func TestRestart(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		l := New(limit, time.Hour)
		l.Restart("new")
		use(t, l, "new", limit-1)

		use(t, l, "a", limit)
		time.Sleep(40 * time.Minute)
		l.Restart("a")
		use(t, l, "a", limit-1)
		time.Sleep(time.Hour - 1) // The new window began at the restart.
		assertRefused(t, l, "a")
		if !l.Used("a") {
			t.Error("the window ended too early")
		}
		time.Sleep(1)
		if l.Used("a") {
			t.Error("the window did not end")
		}
		use(t, l, "a", limit)
	})
}

// TC98
func TestRestartedKeysAreBounded(t *testing.T) {
	t.Parallel()
	l := New(1, time.Hour)
	for i := range maxKeys + maxKeys/5 {
		key := strconv.Itoa(i)
		l.Restart(key)
		if len(l.windows) > maxKeys {
			t.Fatalf("stored keys = %d, want at most %d", len(l.windows), maxKeys)
		}
		if !l.Used(key) {
			t.Fatalf("the newest key, number %d, is not stored", i)
		}
	}
}
