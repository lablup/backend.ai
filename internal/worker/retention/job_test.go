package retentionjob_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
	retentionjob "github.com/lablup/backend.ai/internal/worker/retention"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time                       { return c.now }
func (c *clock) After(time.Duration) <-chan time.Time { return make(chan time.Time) }

type deleteCall struct {
	category retentionpolicy.Category
	cutoff   time.Time
	limit    int
}

// fakeStore holds a number of deletable rows per category and records the calls.
type fakeStore struct {
	policies []retentionpolicy.Policy
	rows     map[string]int
	skip     map[string]bool
	fail     map[string]bool
	calls    []deleteCall
	swept    []entity.RetentionPolicyID
}

func (s *fakeStore) Enabled(context.Context) ([]retentionpolicy.Policy, error) {
	return s.policies, nil
}

func (s *fakeStore) Delete(_ context.Context, c retentionpolicy.Category, cutoff time.Time, limit int) (int, bool, error) {
	s.calls = append(s.calls, deleteCall{c, cutoff, limit})
	switch {
	case s.skip[string(c)]:
		return 0, false, nil
	case s.fail[string(c)]:
		return 0, true, errors.New("boom")
	}
	n := min(s.rows[string(c)], limit)
	s.rows[string(c)] -= n
	return n, true, nil
}

func (s *fakeStore) MarkSwept(_ context.Context, id entity.RetentionPolicyID) error {
	s.swept = append(s.swept, id)
	return nil
}

func policy(c retentionpolicy.Category, days int) retentionpolicy.Policy {
	return retentionpolicy.Policy{ID: entity.NewID[entity.RetentionPolicyKind](uuid.Must(uuid.NewV7())), Category: c, RetentionPeriodDays: days, Enabled: true}
}

func newJob(t *testing.T, s *fakeStore, opts retentionjob.Options) (*retentionjob.Job, time.Time) {
	t.Helper()
	now := time.Unix(1_700_000_000, 0)
	j, err := retentionjob.New(s, opts, &clock{now: now})
	if err != nil {
		t.Fatal(err)
	}
	return j, now
}

// A category is deleted in batches up to the cutoff of its period and recorded when done.
func TestSweepsInBatchesAndRecords(t *testing.T) {
	p := policy(retentionpolicy.CategorySessions, 30)
	s := &fakeStore{policies: []retentionpolicy.Policy{p}, rows: map[string]int{string(p.Category): 250}}
	j, now := newJob(t, s, retentionjob.Options{Batch: 100})
	if err := j.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(s.calls) != 3 || s.rows[string(p.Category)] != 0 {
		t.Errorf("calls = %d, rows left = %d, want 3 calls and none left", len(s.calls), s.rows[string(p.Category)])
	}
	for _, c := range s.calls {
		if want := now.Add(-30 * 24 * time.Hour); !c.cutoff.Equal(want) || c.limit != 100 {
			t.Errorf("call = %+v, want cutoff %s and limit 100", c, want)
		}
	}
	if len(s.swept) != 1 || s.swept[0] != p.ID {
		t.Errorf("swept = %v, want the policy", s.swept)
	}
}

// A category the store does not sweep is skipped without a record, and a failed category does
// not stop the next.
func TestSkipsAndContinuesAfterAFailure(t *testing.T) {
	skipped, failed, ok := policy(retentionpolicy.CategoryProjects, 1), policy(retentionpolicy.CategoryLogs, 1), policy(retentionpolicy.CategoryLogin, 1)
	s := &fakeStore{
		policies: []retentionpolicy.Policy{skipped, failed, ok},
		rows:     map[string]int{string(ok.Category): 5},
		skip:     map[string]bool{string(skipped.Category): true},
		fail:     map[string]bool{string(failed.Category): true},
	}
	j, _ := newJob(t, s, retentionjob.Options{})
	if err := j.Once(t.Context()); err == nil {
		t.Error("Once() error = nil, want the failure of the category")
	}
	if len(s.swept) != 1 || s.swept[0] != ok.ID {
		t.Errorf("swept = %v, want only the category that finished", s.swept)
	}
}

// A pass stops at MaxRows without a record; the next pass continues.
func TestMaxRows(t *testing.T) {
	a, b := policy(retentionpolicy.CategoryLogs, 1), policy(retentionpolicy.CategoryLogin, 1)
	s := &fakeStore{
		policies: []retentionpolicy.Policy{a, b},
		rows:     map[string]int{string(a.Category): 500, string(b.Category): 50},
	}
	j, _ := newJob(t, s, retentionjob.Options{Batch: 100, MaxRows: 200})
	if err := j.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.rows[string(a.Category)] != 300 || s.rows[string(b.Category)] != 50 || len(s.swept) != 0 {
		t.Fatalf("rows = %v, swept = %v, want 300 and 50 left and none recorded", s.rows, s.swept)
	}
	for range 4 {
		if err := j.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if s.rows[string(a.Category)] != 0 || s.rows[string(b.Category)] != 0 || !slices.Contains(s.swept, a.ID) || !slices.Contains(s.swept, b.ID) {
		t.Errorf("rows = %v, swept = %v, want both categories swept", s.rows, s.swept)
	}
}

func TestOptionsComplete(t *testing.T) {
	if _, err := (retentionjob.Options{}).Complete(); err != nil {
		t.Errorf("defaults: %v", err)
	}
	for name, o := range map[string]retentionjob.Options{
		"interval too short": {Interval: time.Second},
		"interval too long":  {Interval: 48 * time.Hour},
		"batch too small":    {Batch: 10},
		"batch too large":    {Batch: 1_000_000},
		"negative max rows":  {MaxRows: -1},
	} {
		if _, err := o.Complete(); err == nil {
			t.Errorf("%s: Complete() error = nil, want an error", name)
		}
	}
}
