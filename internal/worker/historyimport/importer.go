package historyimport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/history"
	workerhistoryimport "github.com/lablup/backend.ai/internal/store/worker/historyimport"
)

// DefaultPeriod is the period of the copy when Options give none.
const DefaultPeriod = 180 * 24 * time.Hour

// DefaultBatch is the number of rows of a batch when Options give none.
const DefaultBatch = 10000

// Options are the tunable values of the copy.
type Options struct {
	// Off turns the copy off.
	Off bool
	// Period is how far back the rows are copied. Zero means DefaultPeriod.
	Period time.Duration
	// Batch is the number of rows read and committed at a time. Zero means DefaultBatch.
	Batch int
}

// Validate rejects a negative value.
func (o Options) Validate() error {
	if o.Period < 0 || o.Batch < 0 {
		return fmt.Errorf("history import: the period and the batch must not be negative: %s, %d", o.Period, o.Batch)
	}
	return nil
}

// Store is the store of the copy (`store/worker/historyimport`).
type Store interface {
	Position(ctx context.Context, source history.Source) (history.ImportPosition, error)
	Read(ctx context.Context, source history.Source, req history.ReadRequest) ([]history.Legacy, error)
	Save(ctx context.Context, source history.Source, b workerhistoryimport.Batch) error
	EnsurePartitions(ctx context.Context, since, now time.Time) error
}

// Importer copies the histories. Build it with New.
type Importer struct {
	store Store
	opts  Options
	log   *slog.Logger
	now   func() time.Time
}

// New returns an Importer on the store. Clock is the time of the call; nil means time.Now.
func New(store Store, opts Options, log *slog.Logger, clock func() time.Time) (*Importer, error) {
	if store == nil || log == nil {
		return nil, errors.New("history import: the store and the logger are required")
	}
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	if opts.Period == 0 {
		opts.Period = DefaultPeriod
	}
	if opts.Batch == 0 {
		opts.Batch = DefaultBatch
	}
	if clock == nil {
		clock = time.Now
	}
	return &Importer{store: store, opts: opts, log: log, now: clock}, nil
}

// Name names the routine.
func (*Importer) Name() string { return "history-import" }

// Run copies every source once. It returns when the copy is done, when the context ends
// (nil) or with the error of the first failure; a failure leaves the committed batches.
func (i *Importer) Run(ctx context.Context) error {
	if i.opts.Off {
		return nil
	}
	now := i.now()
	since := now.Add(-i.opts.Period)
	if err := i.store.EnsurePartitions(ctx, since, now); err != nil {
		return i.fail(ctx, err)
	}
	for _, source := range history.Sources() {
		if err := i.copySource(ctx, source, since); err != nil {
			return i.fail(ctx, err)
		}
	}
	return nil
}

// fail returns nil for the end of the context and the error otherwise.
func (i *Importer) fail(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func (i *Importer) copySource(ctx context.Context, source history.Source, since time.Time) error {
	pos, err := i.store.Position(ctx, source)
	if err != nil {
		return err
	}
	if pos.Completed {
		return nil
	}
	var copied, skipped int
	for {
		rows, err := i.store.Read(ctx, source, history.ReadRequest{Since: since, After: pos, Batch: i.opts.Batch})
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			if pos.CreatedAt.IsZero() {
				break
			}
			if err := i.store.Save(ctx, source, workerhistoryimport.Batch{Last: pos, Done: true}); err != nil {
				return err
			}
			break
		}
		b := workerhistoryimport.Batch{Done: len(rows) < i.opts.Batch}
		for _, r := range rows {
			if out, ok := source.Convert(r); ok {
				b.Rows = append(b.Rows, out)
			} else {
				b.Skipped++
			}
		}
		last := rows[len(rows)-1]
		b.Last = history.ImportPosition{CreatedAt: last.CreatedAt, ID: last.ID}
		if err := i.store.Save(ctx, source, b); err != nil {
			return err
		}
		copied += len(b.Rows)
		skipped += b.Skipped
		pos = b.Last
		if b.Done {
			break
		}
	}
	i.log.InfoContext(ctx, "history import finished", "source", string(source), "copied", copied, "skipped", skipped)
	return nil
}
