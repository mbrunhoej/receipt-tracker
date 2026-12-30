package main

import (
	"context"
	"sync"

	"common/ratelimit"
)

// turns lets each user upload one file at a time. That keeps one user from taking every place, and
// two uploads from both fitting into the same last bit of the quota.
type turns struct {
	mu    sync.Mutex
	users map[int32]*turn
}

type turn struct {
	gate ratelimit.Gate
	// interested counts who is waiting or uploading, so that the last one can clean up.
	interested int
}

func newTurns() *turns { return &turns{users: map[int32]*turn{}} }

// enter waits until the user has no other upload, at most until the context ends. If it returns
// nil, leave must be called.
func (t *turns) enter(ctx context.Context, userID int32) error {
	t.mu.Lock()
	current := t.users[userID]
	if current == nil {
		current = &turn{gate: ratelimit.NewGate(1)}
		t.users[userID] = current
	}
	current.interested++
	t.mu.Unlock()

	err := current.gate.Enter(ctx)
	if err != nil {
		t.forget(userID, current)
	}
	return err
}

func (t *turns) leave(userID int32) {
	t.mu.Lock()
	current := t.users[userID]
	t.mu.Unlock()
	current.gate.Leave()
	t.forget(userID, current)
}

func (t *turns) forget(userID int32, current *turn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	current.interested--
	if current.interested == 0 {
		delete(t.users, userID)
	}
}
