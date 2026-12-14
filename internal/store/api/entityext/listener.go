package entityextstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/store/common/db"
)

const defaultRetryInterval = time.Second

// ListenerOptions is the input of NewListener.
type ListenerOptions struct {
	// RetryInterval is how long Run waits before it connects again after the connection
	// failed. Zero means 1s.
	RetryInterval time.Duration
}

// Listener reloads the states into the registries when another API server changes one. Build
// it with NewListener.
type Listener struct {
	store *Store
	cfg   db.Config
	retry time.Duration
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
	return &Listener{store: store, cfg: cfg, retry: o.RetryInterval}, nil
}

// Run listens on Channel and reloads the states on each notification until ctx ends, then
// returns nil. It reloads once after it listens, so a change committed while it was not
// connected is not lost. A lost connection is logged as a warning and Run connects again
// after RetryInterval; a notification is a hint, and that reload is the guarantee.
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
	if err := l.store.Reload(ctx); err != nil {
		slog.WarnContext(ctx, "entity extension reload failed", "error", err)
	}
	for {
		if _, err := conn.WaitForNotification(ctx); err != nil {
			return err
		}
		if err := l.store.Reload(ctx); err != nil {
			slog.WarnContext(ctx, "entity extension reload failed", "error", err)
		}
	}
}
