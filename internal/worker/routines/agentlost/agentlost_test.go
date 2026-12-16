package agentlost_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/worker/routines/agentlost"
)

type fakeClock struct{ now time.Time }

func (c fakeClock) Now() time.Time { return c.now }

func (fakeClock) After(time.Duration) <-chan time.Time { return make(chan time.Time) }

// fakeStore answers the sizes of the batches in order and records the calls.
type fakeStore struct {
	sizes   []int
	err     error
	befores []time.Time
	limits  []int32
}

func (f *fakeStore) MarkLost(_ context.Context, before time.Time, limit int32) (int, error) {
	f.befores = append(f.befores, before)
	f.limits = append(f.limits, limit)
	if f.err != nil {
		return 0, f.err
	}
	n := f.sizes[0]
	f.sizes = f.sizes[1:]
	return n, nil
}

func opts() agentlost.Options {
	return agentlost.Options{HeartbeatTimeout: time.Minute, CheckInterval: time.Second, Batch: 2}
}

func TestCheckMarksUntilBatchNotFull(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := &fakeStore{sizes: []int{2, 2, 1}}
	r, err := agentlost.New(st, fakeClock{now}, opts())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.limits) != 3 {
		t.Fatalf("calls = %d, want 3", len(st.limits))
	}
	want := now.Add(-time.Minute)
	for _, b := range st.befores {
		if !b.Equal(want) {
			t.Fatalf("before = %s, want %s", b, want)
		}
	}
}

func TestCheckReturnsStoreError(t *testing.T) {
	boom := errors.New("boom")
	r, err := agentlost.New(&fakeStore{err: boom}, fakeClock{time.Now()}, opts())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Check(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
}

func TestNewRejectsBadOptions(t *testing.T) {
	bad := opts()
	bad.Batch = 0
	if _, err := agentlost.New(&fakeStore{}, fakeClock{}, bad); err == nil {
		t.Fatal("expected an error for a zero batch")
	}
	if _, err := agentlost.New(nil, fakeClock{}, opts()); err == nil {
		t.Fatal("expected an error for a nil store")
	}
}

func TestRunStopsWithContext(t *testing.T) {
	st := &fakeStore{sizes: []int{0}}
	r, err := agentlost.New(st, fakeClock{time.Now()}, opts())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 0)
	defer cancel()
	if err := r.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if len(st.limits) != 1 {
		t.Fatalf("checks = %d, want 1", len(st.limits))
	}
}
