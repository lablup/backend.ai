package oauthkit

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/lablup/backend.ai/internal/authplugin"
)

// Flight runs one call at a time: a caller that arrives while a call runs waits for its result
// instead of starting another. The zero value is ready.
type Flight struct {
	mu  sync.Mutex
	cur *flightCall
}

type flightCall struct {
	done chan struct{}
	err  error
}

// flightTimeout bounds a call: it runs on a context the leader's cancel does not end, since the
// waiters take its result.
const flightTimeout = 30 * time.Second

// Do runs fn, or waits for the call that runs and returns its result. The caller that starts the
// call runs fn itself, on a context that keeps the values of its ctx and ends with flightTimeout
// and not with the cancel of ctx. A waiter returns the error of its own ctx when that ends first.
// The call is cleared when fn returns or panics.
func (f *Flight) Do(ctx context.Context, fn func(context.Context) error) error {
	c, leader := f.join()
	if !leader {
		return wait(ctx, c)
	}
	c.err = fmt.Errorf("%w: the call did not finish", authplugin.ErrUnavailable)
	defer func() {
		f.finish()
		close(c.done)
	}()
	run, cancel := context.WithTimeout(context.WithoutCancel(ctx), flightTimeout)
	defer cancel()
	c.err = fn(run)
	return c.err
}

// join returns the running call, or starts one and says the caller leads it.
func (f *Flight) join() (*flightCall, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cur != nil {
		return f.cur, false
	}
	f.cur = &flightCall{done: make(chan struct{})}
	return f.cur, true
}

func (f *Flight) finish() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cur = nil
}

func wait(ctx context.Context, c *flightCall) error {
	select {
	case <-c.done:
		return c.err
	case <-ctx.Done():
		return fmt.Errorf("%w: %w", authplugin.ErrUnavailable, ctx.Err())
	}
}

// CheckEndpoint checks that raw is an address a plugin may call: https (http only when
// allowHTTP), a host, no user and no fragment.
func CheckEndpoint(name, raw string, allowHTTP bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("%s is not an address", name)
	}
	if u.Scheme == "https" || (allowHTTP && u.Scheme == "http") {
		return nil
	}
	return fmt.Errorf("%s must be an https address", name)
}
