package entityextstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/store/common/db"
)

const (
	defaultRetryInterval  = time.Second
	defaultReloadInterval = 30 * time.Second
	defaultReloadTimeout  = 10 * time.Second
)

// ListenerOptions is the input of NewListener.
type ListenerOptions struct {
	// RetryInterval is how long Run waits before it connects again after the connection
	// failed. Zero means 1s.
	RetryInterval time.Duration
	// ReloadInterval is the period of the reload that does not wait for a notification: a
	// change whose notification was lost is applied within this time. Zero means 30s.
	ReloadInterval time.Duration
	// ReloadTimeout bounds one reload, so a query that does not return cannot stop the loop.
	// A reload that runs out of time is a failed reload. Zero means 10s.
	ReloadTimeout time.Duration
}

// Listener reloads the states into the registries when another API server changes one. Build
// it with NewListener.
type Listener struct {
	store  *Store
	cfg    db.Config
	retry  time.Duration
	reload time.Duration
	// timeout bounds one reload.
	timeout time.Duration
	// failing is true after a failed reload until the next success, so a failure is logged once.
	failing bool
}

// NewListener returns a Listener that reloads through store. cfg is the completed
// connection config: the listener opens its own direct connection with db.OpenListener.
func NewListener(store *Store, cfg db.Config, o ListenerOptions) (*Listener, error) {
	if store == nil {
		return nil, errors.New("entity extension listener: store is required")
	}
	if o.RetryInterval < 0 {
		return nil, fmt.Errorf("entity extension listener: retry interval must not be negative: %s", o.RetryInterval)
	}
	if o.RetryInterval == 0 {
		o.RetryInterval = defaultRetryInterval
	}
	if o.ReloadInterval < 0 {
		return nil, fmt.Errorf("entity extension listener: reload interval must not be negative: %s", o.ReloadInterval)
	}
	if o.ReloadInterval == 0 {
		o.ReloadInterval = defaultReloadInterval
	}
	if o.ReloadTimeout < 0 {
		return nil, fmt.Errorf("entity extension listener: reload timeout must not be negative: %s", o.ReloadTimeout)
	}
	if o.ReloadTimeout == 0 {
		o.ReloadTimeout = defaultReloadTimeout
	}
	return &Listener{store: store, cfg: cfg, retry: o.RetryInterval, reload: o.ReloadInterval, timeout: o.ReloadTimeout}, nil
}

// Run reloads the states until ctx ends, then returns nil. One loop reloads after it listens
// (and again after each reconnect), on each notification and every ReloadInterval, so a lost
// notification, a failed send and a failed reload delay a change by ReloadInterval at most. A
// lost connection is logged as a warning and Run connects again after RetryInterval.
func (l *Listener) Run(ctx context.Context) error {
	for {
		err := l.listen(ctx)
		if ctx.Err() != nil {
			return nil
		}
		slog.WarnContext(ctx, "entity extension listener stopped", "error", err)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(l.retry):
		}
	}
}

// listen runs one connection until it fails or ctx ends.
func (l *Listener) listen(ctx context.Context) error {
	conn, err := db.OpenListener(ctx, l.cfg)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	if _, err := conn.Exec(ctx, "LISTEN "+Channel); err != nil {
		return fmt.Errorf("listen on %s: %w", Channel, err)
	}
	l.reloadStates(ctx)
	// A wait ends at the next tick, as a ticker would: the loop has no goroutine.
	next := time.Now().Add(l.reload)
	for {
		ticked, err := waitUntil(ctx, conn, next)
		if err != nil {
			return err
		}
		l.reloadStates(ctx)
		if ticked {
			next = next.Add(l.reload)
			if now := time.Now(); next.Before(now) {
				next = now.Add(l.reload)
			}
		}
	}
}

// waitUntil waits for a notification until the deadline. It returns false for a notification
// and true when the deadline passed; a failure of the connection or the end of ctx is the
// error. A deadline does not close the connection.
func waitUntil(ctx context.Context, conn *pgx.Conn, deadline time.Time) (bool, error) {
	wctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	_, err := conn.WaitForNotification(wctx)
	switch {
	case err == nil:
		return false, nil
	case wctx.Err() != nil && ctx.Err() == nil:
		return true, nil
	}
	return false, err
}

// reloadWithin runs one reload with the time limit of the listener.
func (l *Listener) reloadWithin(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, l.timeout)
	defer cancel()
	return l.store.Reload(ctx)
}

// reloadStates reloads and logs a failure once until the next success. It never stops the loop.
func (l *Listener) reloadStates(ctx context.Context) {
	err := l.reloadWithin(ctx)
	switch {
	case err != nil && ctx.Err() == nil && !l.failing:
		slog.WarnContext(ctx, "entity extension reload failed; the next tick retries", "error", err)
		l.failing = true
	case err == nil && l.failing:
		slog.InfoContext(ctx, "entity extension reload recovered")
		l.failing = false
	}
}
