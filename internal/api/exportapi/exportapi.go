package exportapi

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
)

// The defaults of Options.
const (
	// DefaultMaxRows is the number of rows an export with no limit may match.
	DefaultMaxRows = 100_000
	// DefaultMaxConcurrent is the number of exports that run at once.
	DefaultMaxConcurrent = 4
	// DefaultMaxDuration is the time one export may take, from the start of its read to the last
	// flush. It bounds the read transaction a slow client would hold open.
	DefaultMaxDuration = 10 * time.Minute
)

// flushRows is the number of rows between two flushes of the response.
const flushRows = 1000

// byteOrderMark is the UTF-8 byte order mark.
const byteOrderMark = "\xEF\xBB\xBF"

// Options are the tunable values of the exports. A zero value is the default.
type Options struct {
	// MaxRows is the number of rows an export with no limit may match. An export that matches more
	// is a bad request unless the request gives a limit, which cuts the output to it.
	MaxRows int
	// MaxConcurrent is the number of exports that run at once; the next one answers 429.
	MaxConcurrent int
	// MaxDuration is the time one export may take. Zero means DefaultMaxDuration.
	MaxDuration time.Duration
}

// Exporter holds the limits every export of the server shares. Build it once with New.
type Exporter struct {
	maxRows     int
	maxDuration time.Duration
	slots       chan struct{}
}

// New returns the Exporter of o.
func New(o Options) (*Exporter, error) {
	switch {
	case o.MaxRows < 0:
		return nil, fmt.Errorf("export: the row cap must not be negative: %d", o.MaxRows)
	case o.MaxConcurrent < 0:
		return nil, fmt.Errorf("export: the number of concurrent exports must not be negative: %d", o.MaxConcurrent)
	case o.MaxDuration < 0:
		return nil, fmt.Errorf("export: the time limit must not be negative: %s", o.MaxDuration)
	}
	if o.MaxRows == 0 {
		o.MaxRows = DefaultMaxRows
	}
	if o.MaxConcurrent == 0 {
		o.MaxConcurrent = DefaultMaxConcurrent
	}
	if o.MaxDuration == 0 {
		o.MaxDuration = DefaultMaxDuration
	}
	return &Exporter{maxRows: o.MaxRows, maxDuration: o.MaxDuration, slots: make(chan struct{}, o.MaxConcurrent)}, nil
}

// MaxRows is the row cap of an export with no limit.
func (e *Exporter) MaxRows() int { return e.maxRows }

// acquire takes the place of a running export, or answers TooManyRequests when every place is
// taken. The caller releases it with the returned function.
func (e *Exporter) acquire(t entity.Type) (func(), error) {
	select {
	case e.slots <- struct{}{}:
		return func() { <-e.slots }, nil
	default:
		return nil, errcode.NewEntity(t, errcode.Search, errcode.TooManyRequests).WithMsg("too many exports are running")
	}
}

// Source runs the export of one request on a store: it streams the rows to the sink.
type Source[T any] interface {
	Export(ctx context.Context, sink export.Sink[T]) error
}

// SourceFunc is a function that is a Source, as http.HandlerFunc is a Handler: the handler wraps
// the call of the store method of the request in it.
type SourceFunc[T any] func(ctx context.Context, sink export.Sink[T]) error

// Export calls f.
func (f SourceFunc[T]) Export(ctx context.Context, sink export.Sink[T]) error { return f(ctx, sink) }

// Response is the CSV response of one export request. A strict handler returns a type that embeds
// it and has the Visit method of its operation, which calls Write.
type Response[T any] struct {
	// Context is the context of the request.
	Context  context.Context
	Exporter *Exporter
	// Entity names the entity of the errors.
	Entity entity.Type
	// File is the name of the downloaded file, with no extension.
	File     string
	Table    export.Table[T]
	Encoding export.Encoding
	// Limit cuts the output to that many rows; zero means no limit.
	Limit  int
	Source Source[T]
}

// Write runs the export and writes the CSV to w. An error before the first byte (a limit above the
// cap, no place for another export, a refusal of the gate, a row count over the cap) is returned
// for the problem response. An error after the header is sent cannot change the status: it is
// logged and the connection is aborted, so the client sees a truncated body, not a complete one.
func (r Response[T]) Write(w http.ResponseWriter) error {
	if r.Limit > r.Exporter.maxRows {
		return r.invalid(fmt.Sprintf("the limit %d is over the export cap of %d rows", r.Limit, r.Exporter.maxRows))
	}
	release, err := r.Exporter.acquire(r.Entity)
	if err != nil {
		return err
	}
	defer release()
	ctx, cancel := context.WithTimeout(r.Context, r.Exporter.maxDuration)
	defer cancel()
	s := &sink[T]{r: r, ctx: ctx, w: w, out: csv.NewWriter(w), deadline: time.Now().Add(r.Exporter.maxDuration)}
	s.out.UseCRLF = true
	// The deadline of the connection ends with the export, so the next request of a keep-alive
	// connection is not cut by it.
	defer s.clearDeadline()
	err = r.Source.Export(ctx, s)
	if err == nil && !s.ended {
		err = errors.New("export: the store sent no row count")
	}
	switch {
	case err == nil:
		return nil
	case !s.started:
		if r.Context.Err() == nil && ctx.Err() != nil {
			return errcode.NewEntity(r.Entity, errcode.Search, errcode.Unavailable).WithMsg(fmt.Sprintf("the export took longer than %s", r.Exporter.maxDuration))
		}
		return err
	}
	slog.ErrorContext(r.Context, "export aborted after the header was sent", "entity", string(r.Entity), "rows", s.rows, "error", err)
	panic(http.ErrAbortHandler)
}

func (r Response[T]) invalid(msg string) error {
	return errcode.NewEntity(r.Entity, errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// sink writes the rows of an export as CSV.
type sink[T any] struct {
	r       Response[T]
	ctx     context.Context
	w       http.ResponseWriter
	out     *csv.Writer
	started bool
	ended   bool
	// deadline is the end of the time limit of the export.
	deadline time.Time
	// canFlush is whether the writer sends what is buffered; it is set when the header is sent.
	canFlush bool
	rows     int
}

// Begin refuses an export that matches more rows than the cap and has no limit, before anything is
// written, and else writes the header of the response and the header row.
func (s *sink[T]) Begin(total int) error {
	if s.r.Limit == 0 && total > s.r.Exporter.maxRows {
		return s.r.invalid(fmt.Sprintf("the search matches %d rows, over the export cap of %d rows: narrow the filter or give a limit", total, s.r.Exporter.maxRows))
	}
	// A write blocked on a slow client is not interrupted by the context: the deadline of the
	// connection ends it. It is set with the header, so an error response before it is not cut.
	_ = http.NewResponseController(s.w).SetWriteDeadline(s.deadline)
	h := s.w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", s.r.File+".csv"))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	s.w.WriteHeader(http.StatusOK)
	s.started = true
	if s.r.Encoding == export.EncodingUTF8BOM {
		if _, err := s.w.Write([]byte(byteOrderMark)); err != nil {
			return err
		}
	}
	if err := s.out.Write(s.r.Table.Header()); err != nil {
		return err
	}
	// A writer that cannot flush sends the rows with the end of the response.
	s.out.Flush()
	if err := s.out.Error(); err != nil {
		return err
	}
	s.canFlush = http.NewResponseController(s.w).Flush() == nil
	return nil
}

// Write writes one row, and flushes the response after every flushRows rows.
func (s *sink[T]) Write(item T) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if err := s.out.Write(s.r.Table.Row(item)); err != nil {
		return err
	}
	s.rows++
	if s.rows%flushRows == 0 {
		return s.flush()
	}
	return nil
}

// clearDeadline lifts the write deadline Begin set.
func (s *sink[T]) clearDeadline() {
	if s.started {
		_ = http.NewResponseController(s.w).SetWriteDeadline(time.Time{})
	}
}

// End writes what is buffered and sends it. The store records the audit entry of the export only
// after End returned nil, so an entry means the last rows left the server.
func (s *sink[T]) End() error {
	if !s.started {
		return errors.New("export: the store sent no row count")
	}
	if err := s.flush(); err != nil {
		return err
	}
	s.ended = true
	return nil
}

// flush writes the buffered rows to the response and sends them to the client.
func (s *sink[T]) flush() error {
	s.out.Flush()
	if err := s.out.Error(); err != nil {
		return err
	}
	if !s.canFlush {
		return nil
	}
	return http.NewResponseController(s.w).Flush()
}
