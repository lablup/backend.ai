package reconcile

import (
	"sync"
	"testing"
	"time"
)

const waitLimit = 10 * time.Second

// recv returns the next value of ch, or fails the test after waitLimit.
func recv[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(waitLimit):
		t.Fatal("timed out waiting for an event")
		panic("unreachable")
	}
}

// fakeClock is a Clock whose time moves only with Advance. Each After sends one value on
// armed, so a test waits for the timer of a loop before it advances the time.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []fakeTimer
	armed  chan struct{}
}

type fakeTimer struct {
	at time.Time
	ch chan time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Unix(1_700_000_000, 0), armed: make(chan struct{}, 64)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	ch := c.arm(d)
	c.armed <- struct{}{}
	return ch
}

func (c *fakeClock) arm(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	c.timers = append(c.timers, fakeTimer{at: c.now.Add(d), ch: ch})
	return ch
}

// awaitTimer blocks until the next After.
func (c *fakeClock) awaitTimer(t *testing.T) {
	t.Helper()
	recv(t, c.armed)
}

// nextTimer returns the time of the earliest armed timer.
func (c *fakeClock) nextTimer() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	var at time.Time
	for _, tm := range c.timers {
		if at.IsZero() || tm.at.Before(at) {
			at = tm.at
		}
	}
	return at
}

// Advance moves the time and fires the timers that are due.
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	kept := c.timers[:0]
	for _, tm := range c.timers {
		if tm.at.After(c.now) {
			kept = append(kept, tm)
			continue
		}
		tm.ch <- c.now
	}
	c.timers = kept
}

// drive advances c by the poll each time a loop arms a timer, until ch has a value. It does
// not depend on which timer a loop arms first, so a handling that ends late still reaches
// the value.
func drive[T any](t *testing.T, c *fakeClock, ch <-chan T) T {
	t.Helper()
	limit := time.After(waitLimit)
	for {
		select {
		case v := <-ch:
			return v
		case <-c.armed:
			c.Advance(testPoll)
		case <-limit:
			t.Fatal("timed out driving the clock to an event")
			panic("unreachable")
		}
	}
}
