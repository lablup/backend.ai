package wakeup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	sqlgen "github.com/lablup/backend.ai/internal/store/common/wakeup/internal/sqlgen"
)

// Channel is the NOTIFY channel of the wake-up of the reconcilers. The payload is an
// entity.Type. Options.Channel names another channel for another notifier.
const Channel = "reconcile"

const defaultInterval = 50 * time.Millisecond

// DB is a pool or a transaction.
type DB = sqlgen.DBTX

// Options is the input of New.
type Options struct {
	// Channel is the NOTIFY channel. Zero means Channel.
	Channel string
	// Interval is the tick of Run: each tick sends one NOTIFY for each entity type marked
	// since the last tick. Zero means 50ms.
	Interval time.Duration
}

// Notifier collects the signals of Notify and sends them from Run. Build it with New.
type Notifier struct {
	db       DB
	q        *sqlgen.Queries
	channel  string
	interval time.Duration

	mu      sync.Mutex
	pending map[string]struct{}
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
	if o.Channel == "" {
		o.Channel = Channel
	}
	return &Notifier{
		db:       db,
		q:        sqlgen.New(),
		channel:  o.Channel,
		interval: o.Interval,
		pending:  map[string]struct{}{},
	}, nil
}

// Notify marks t and returns at once. Call it after the commit of the write. Run sends the
// mark at its next tick, so a mark made while Run is not running waits for it.
func (n *Notifier) Notify(t entity.Type) {
	n.mark(string(t))
}

// NotifyPayload marks a payload of a notifier of another channel and returns at once, as
// Notify does.
func (n *Notifier) NotifyPayload(payload string) {
	n.mark(payload)
}

// Run sends the marks every Interval until ctx ends and then returns nil. A tick sends one
// NOTIFY for each type marked since the last tick and nothing when none is marked.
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

// flush sends one NOTIFY for each marked type and clears the marks. A failure to send is
// logged as a warning and the mark is dropped.
func (n *Notifier) flush(ctx context.Context) {
	for _, p := range n.take() {
		if err := n.send(ctx, p); err != nil {
			slog.WarnContext(ctx, "wake-up notification failed", "channel", n.channel, "payload", p, "error", err)
		}
	}
}

func (n *Notifier) mark(payload string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.pending[payload] = struct{}{}
}

// take returns the marked payloads and clears the marks.
func (n *Notifier) take() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	payloads := make([]string, 0, len(n.pending))
	for p := range n.pending {
		payloads = append(payloads, p)
	}
	clear(n.pending)
	return payloads
}

func (n *Notifier) send(ctx context.Context, payload string) error {
	if err := n.q.Notify(ctx, n.db, sqlgen.NotifyParams{Channel: n.channel, Payload: payload}); err != nil {
		return fmt.Errorf("notify %s: %w", n.channel, err)
	}
	return nil
}
