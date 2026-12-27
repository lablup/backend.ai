package pipeline

import (
	"context"
	"math/rand/v2"
	"time"
)

const (
	defaultDeadlockAttempts = 3
	defaultDeadlockMaxDelay = 50 * time.Millisecond
)

// DeadlockOptions is how a write that ends in a deadlock runs again in a new transaction.
type DeadlockOptions struct {
	// Attempts is how many times a write runs at most, the first run included. Zero means 3.
	Attempts int
	// MaxDelay bounds the random wait between two runs. Zero means 50ms.
	MaxDelay time.Duration
}

func (o DeadlockOptions) attempts() int {
	if o.Attempts <= 0 {
		return defaultDeadlockAttempts
	}
	return o.Attempts
}

// wait waits a random time up to MaxDelay, so two writes that deadlocked do not meet again at
// once. It returns the error of ctx when ctx ends first.
func (o DeadlockOptions) wait(ctx context.Context) error {
	limit := o.MaxDelay
	if limit <= 0 {
		limit = defaultDeadlockMaxDelay
	}
	timer := time.NewTimer(rand.N(limit))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}
