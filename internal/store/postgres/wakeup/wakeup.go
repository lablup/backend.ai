package wakeup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	sqlgen "github.com/lablup/backend.ai/internal/store/postgres/wakeup/internal/sqlgen"
)

// Channel is the NOTIFY channel of the wake-up. The payload is an entity.Type.
const Channel = "reconcile"

const defaultInterval = 50 * time.Millisecond

// DB is a pool or a transaction.
type DB = sqlgen.DBTX

// Options is the input of New.
type Options struct {
	// Interval is how long Run collects the signals before it sends one NOTIFY for each
	// entity type. Zero means 50ms.
	Interval time.Duration
}

// Notifier collects the signals of Notify and sends them from Run. Build it with New.
type Notifier struct {
	db       DB
	q        *sqlgen.Queries
	interval time.Duration
	signal   chan struct{}

	mu      sync.Mutex
	pending map[entity.Type]struct{}
}

// New returns a Notifier that sends on db, the primary pool: a NOTIFY runs in its own
// transaction after the commit of the write.
func New(db DB, o Options) (*Notifier, error) {
	if db == nil {
		return nil, errors.New("wakeup: db is required")
	}
	if o.Interval < 0 {
		return nil, fmt.Errorf("wakeup: interval must not be negative: %s", o.Interval)
	}
	if o.Interval == 0 {
		o.Interval = defaultInterval
	}
	return &Notifier{
		db:       db,
		q:        sqlgen.New(),
		interval: o.Interval,
		signal:   make(chan struct{}, 1),
		pending:  map[entity.Type]struct{}{},
	}, nil
}

// Notify marks t and returns at once. Call it after the commit of the write. Run sends the
// mark, so a mark made while Run is not running waits for it.
func (n *Notifier) Notify(t entity.Type) {
	n.mark(t)
	select {
	case n.signal <- struct{}{}:
	default:
	}
}

// Run sends the marks until ctx ends and then returns nil. After the first signal it waits
// Interval, then sends one NOTIFY for each marked type. A failure to send is logged and
// the mark is dropped.
func (n *Notifier) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-n.signal:
		}
		timer := time.NewTimer(n.interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		for _, t := range n.take() {
			if err := n.send(ctx, t); err != nil {
				slog.WarnContext(ctx, "wake-up notification failed", "entity_type", string(t), "error", err)
			}
		}
	}
}

func (n *Notifier) mark(t entity.Type) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.pending[t] = struct{}{}
}

// take returns the marked types and clears the marks.
func (n *Notifier) take() []entity.Type {
	n.mu.Lock()
	defer n.mu.Unlock()
	types := make([]entity.Type, 0, len(n.pending))
	for t := range n.pending {
		types = append(types, t)
	}
	clear(n.pending)
	return types
}

func (n *Notifier) send(ctx context.Context, t entity.Type) error {
	if err := n.q.Notify(ctx, n.db, sqlgen.NotifyParams{Channel: Channel, Payload: string(t)}); err != nil {
		return fmt.Errorf("notify %s: %w", Channel, err)
	}
	return nil
}
