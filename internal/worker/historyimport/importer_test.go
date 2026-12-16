package historyimport_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/history"
	workerhistoryimport "github.com/lablup/backend.ai/internal/store/worker/historyimport"
	"github.com/lablup/backend.ai/internal/worker/historyimport"
)

// fake is an in-memory Store: the old rows of the sources, the position of each source and the
// rows copied, which a repeated row would show twice.
type fake struct {
	old       map[history.Source][]history.Legacy
	positions map[history.Source]history.ImportPosition
	copied    map[history.Source][]history.Imported
	partition [2]time.Time
	// failAfter is the number of saves that succeed before the next one fails; negative never.
	failAfter int
}

func newFake() *fake {
	return &fake{
		old: make(map[history.Source][]history.Legacy), positions: make(map[history.Source]history.ImportPosition),
		copied: make(map[history.Source][]history.Imported), failAfter: -1,
	}
}

func (f *fake) Position(_ context.Context, s history.Source) (history.ImportPosition, error) {
	return f.positions[s], nil
}

func (f *fake) EnsurePartitions(_ context.Context, since, now time.Time) error {
	f.partition = [2]time.Time{since, now}
	return nil
}

// Read returns the rows after the position, newest first, as the store does.
func (f *fake) Read(_ context.Context, s history.Source, req history.ReadRequest) ([]history.Legacy, error) {
	since, pos, batch := req.Since, req.After, req.Batch
	var out []history.Legacy
	for _, r := range f.old[s] {
		if r.CreatedAt.Before(since) {
			continue
		}
		if !pos.CreatedAt.IsZero() && (r.CreatedAt.After(pos.CreatedAt) || r.CreatedAt.Equal(pos.CreatedAt) && r.ID.String() >= pos.ID.String()) {
			continue
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b history.Legacy) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return -1 * compareID(a.ID, b.ID)
	})
	return out[:min(batch, len(out))], nil
}

func compareID(a, b uuid.UUID) int {
	switch {
	case a.String() < b.String():
		return -1
	case a.String() > b.String():
		return 1
	}
	return 0
}

func (f *fake) Save(_ context.Context, s history.Source, b workerhistoryimport.Batch) error {
	if f.failAfter == 0 {
		return crash{}
	}
	if f.failAfter > 0 {
		f.failAfter--
	}
	f.copied[s] = append(f.copied[s], b.Rows...)
	p := f.positions[s]
	f.positions[s] = history.ImportPosition{CreatedAt: b.Last.CreatedAt, ID: b.Last.ID, Skipped: p.Skipped + int64(b.Skipped), Completed: b.Done}
	return nil
}

// crash is the error a fake save fails with.
type crash struct{}

func (crash) Error() string { return "crash" }

func clockNow() time.Time { return time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC) }

// seed adds n session rows an hour apart, the newest an hour old, and one row older than the period.
func (f *fake) seed(n int) {
	state := "pending"
	for i := range n {
		f.old[history.SourceSession] = append(f.old[history.SourceSession], history.Legacy{
			ID: uuid.Must(uuid.NewV7()), TargetID: uuid.Must(uuid.NewV7()), Phase: "p", To: &state, Result: "success",
			Attempts: 1, CreatedAt: clockNow().Add(-time.Duration(i+1) * time.Hour),
		})
	}
	f.old[history.SourceSession] = append(f.old[history.SourceSession], history.Legacy{
		ID: uuid.Must(uuid.NewV7()), TargetID: uuid.Must(uuid.NewV7()), To: &state, Result: "success",
		Attempts: 1, CreatedAt: clockNow().Add(-200 * 24 * time.Hour),
	})
	skipped := "error"
	f.old[history.SourceKernel] = []history.Legacy{{
		ID: uuid.Must(uuid.NewV7()), TargetID: uuid.Must(uuid.NewV7()), To: &skipped, Result: "success", Attempts: 1, CreatedAt: clockNow().Add(-time.Hour),
	}}
}

func importer(t *testing.T, f *fake, opts historyimport.Options) *historyimport.Importer {
	t.Helper()
	i, err := historyimport.New(f, opts, slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return clockNow() })
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func ids(rows []history.Imported) []uuid.UUID {
	out := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func TestTheCopyKeepsThePeriodAndSkipsWhatIsNotCopied(t *testing.T) {
	f := newFake()
	f.seed(25)
	if err := importer(t, f, historyimport.Options{Batch: 10}).Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := len(f.copied[history.SourceSession]); got != 25 {
		t.Errorf("session rows = %d, want 25: the row older than the period is not copied", got)
	}
	if len(f.copied[history.SourceKernel]) != 0 || f.positions[history.SourceKernel].Skipped != 1 {
		t.Errorf("kernel rows = %d, skipped = %d; want 0 and 1", len(f.copied[history.SourceKernel]), f.positions[history.SourceKernel].Skipped)
	}
	for _, s := range history.Sources() {
		if f.positions[s].CreatedAt.IsZero() != (len(f.old[s]) == 0) {
			t.Errorf("%s: position = %+v", s, f.positions[s])
		}
	}
	if !f.positions[history.SourceSession].Completed {
		t.Error("the session copy is not completed")
	}
	want := clockNow().Add(-historyimport.DefaultPeriod)
	if !f.partition[0].Equal(want) || !f.partition[1].Equal(clockNow()) {
		t.Errorf("partitions are ensured for %v, want %v to %v", f.partition, want, clockNow())
	}
}

// A worker that stops in the middle of a copy goes on after the last committed batch, and a
// row is copied once.
func TestARestartInTheMiddleOfTheCopyDoesNotRepeatARow(t *testing.T) {
	f := newFake()
	f.seed(25)
	f.failAfter = 2
	if err := importer(t, f, historyimport.Options{Batch: 10}).Run(t.Context()); !errors.Is(err, crash{}) {
		t.Fatalf("Run = %v, want the crash", err)
	}
	if got := len(f.copied[history.SourceSession]); got != 20 || f.positions[history.SourceSession].Completed {
		t.Fatalf("after the crash: %d rows, position %+v", got, f.positions[history.SourceSession])
	}
	f.failAfter = -1
	if err := importer(t, f, historyimport.Options{Batch: 10}).Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := ids(f.copied[history.SourceSession])
	if len(got) != 25 {
		t.Fatalf("rows = %d, want 25", len(got))
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range got {
		if seen[id] {
			t.Errorf("row %s is copied twice", id)
		}
		seen[id] = true
	}
	// A third run reads nothing: the copy is completed.
	before := len(f.copied[history.SourceSession])
	if err := importer(t, f, historyimport.Options{Batch: 10}).Run(t.Context()); err != nil || len(f.copied[history.SourceSession]) != before {
		t.Errorf("a finished copy ran again: %v", err)
	}
}

func TestTheCopyIsOff(t *testing.T) {
	f := newFake()
	f.seed(3)
	if err := importer(t, f, historyimport.Options{Off: true}).Run(t.Context()); err != nil || len(f.copied[history.SourceSession]) != 0 || !f.partition[0].IsZero() {
		t.Errorf("an off copy ran: %v", err)
	}
}

func TestOptionsRejectANegativeValue(t *testing.T) {
	for _, o := range []historyimport.Options{{Period: -time.Hour}, {Batch: -1}} {
		if _, err := historyimport.New(newFake(), o, slog.New(slog.NewTextHandler(io.Discard, nil)), nil); err == nil {
			t.Errorf("New(%+v) error = nil", o)
		}
	}
}

func TestACanceledContextEndsTheCopyWithoutAnError(t *testing.T) {
	f := newFake()
	f.seed(3)
	ctx, cancel := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer cancel()
	f.failAfter = 0
	if err := importer(t, f, historyimport.Options{}).Run(ctx); err != nil {
		t.Errorf("Run = %v", err)
	}
}
