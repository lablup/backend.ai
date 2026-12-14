package entityextstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/entityext/internal/sqlgen"
)

// Channel is the NOTIFY channel of the change of an enabled state. The payload is an
// entityext.Kind.
const Channel = "entity_extensions"

const defaultInterval = 50 * time.Millisecond

// DB is a pool or a transaction.
type DB = sqlgen.DBTX

// NotifierOptions is the input of NewNotifier.
type NotifierOptions struct {
	// Interval is the tick of Run: each tick sends one NOTIFY for each kind marked since the
	// last tick. Zero means 50ms.
	Interval time.Duration
}

// Notifier tells the other API servers that the states of a kind changed. Notify marks the
// kind and Run sends the marks, as store/common/wakeup does. A notification is a hint: the
// reload at startup and after a reconnect is the guarantee. Build it with NewNotifier.
type Notifier struct {
	db       DB
	q        *sqlgen.Queries
	interval time.Duration

	mu      sync.Mutex
	pending map[entityext.Kind]struct{}
}

// NewNotifier returns a Notifier that sends on db, the primary pool: a NOTIFY runs in its
// own transaction after the commit of the write.
func NewNotifier(db DB, o NotifierOptions) (*Notifier, error) {
	if db == nil {
		return nil, errors.New("entity extension notifier: db is required")
	}
	if o.Interval < 0 {
		return nil, fmt.Errorf("entity extension notifier: interval must not be negative: %s", o.Interval)
	}
	if o.Interval == 0 {
		o.Interval = defaultInterval
	}
	return &Notifier{db: db, q: sqlgen.New(), interval: o.Interval, pending: map[entityext.Kind]struct{}{}}, nil
}

// Notify marks the kind and returns at once. Call it after the commit of the change. Run
// sends the mark at its next tick, so a mark made while Run is not running waits for it.
func (n *Notifier) Notify(kind entityext.Kind) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.pending[kind] = struct{}{}
}

// Run sends the marks every Interval until ctx ends and then returns nil. A tick sends one
// NOTIFY for each kind marked since the last tick and nothing when none is marked.
func (n *Notifier) Run(ctx context.Context) error {
	ticker := time.NewTicker(n.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			n.flush(ctx)
		}
	}
}

// flush sends one NOTIFY for each marked kind and clears the marks. A failure to send is
// logged as a warning and the mark is dropped.
func (n *Notifier) flush(ctx context.Context) {
	for _, kind := range n.take() {
		if err := n.q.Notify(ctx, n.db, sqlgen.NotifyParams{Channel: Channel, Payload: string(kind)}); err != nil {
			slog.WarnContext(ctx, "entity extension notification failed", "kind", string(kind), "error", err)
		}
	}
}

// take returns the marked kinds and clears the marks.
func (n *Notifier) take() []entityext.Kind {
	n.mu.Lock()
	defer n.mu.Unlock()
	kinds := make([]entityext.Kind, 0, len(n.pending))
	for k := range n.pending {
		kinds = append(kinds, k)
	}
	clear(n.pending)
	return kinds
}
