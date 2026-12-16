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
	"github.com/lablup/backend.ai/internal/domain/retentionsweep"
	retentionjob "github.com/lablup/backend.ai/internal/worker/retention"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time                       { return c.now }
func (c *clock) After(time.Duration) <-chan time.Time { return make(chan time.Time) }

type deleteCall struct {
	category retentionpolicy.Category
	limit    int
}

// fakeStore holds a number of deletable rows per category and records the calls.
type fakeStore struct {
	policies []retentionpolicy.Policy
	rows     map[string]int
	skip     map[string]bool
	fail     map[string]bool
	failed   map[string]int
	partial  map[string]bool
	stuck    map[string]bool
	calls    []deleteCall
	swept    []entity.RetentionPolicyID
}

func (s *fakeStore) Enabled(context.Context) ([]retentionpolicy.Policy, error) {
	return s.policies, nil
}

func (s *fakeStore) Delete(_ context.Context, p retentionpolicy.Policy, limit int) (retentionsweep.Result, error) {
	c := string(p.Category)
	s.calls = append(s.calls, deleteCall{p.Category, limit})
	switch {
	case s.skip[c]:
		return retentionsweep.Result{}, nil
	case s.fail[c]:
		return retentionsweep.Result{Deleted: s.failed[c]}, errors.New("boom")
	case s.stuck[c]:
		return retentionsweep.Result{Supported: true, More: true, Complete: true}, nil
	}
	n := min(s.rows[c], limit)
	s.rows[c] -= n
	return retentionsweep.Result{Supported: true, Deleted: n, More: s.rows[c] > 0, Complete: !s.partial[c]}, nil
}

func (s *fakeStore) MarkSwept(_ context.Context, id entity.RetentionPolicyID) error {
	s.swept = append(s.swept, id)
	return nil
}

func policy(c retentionpolicy.Category, days int) retentionpolicy.Policy {
	return retentionpolicy.Policy{ID: entity.NewID[entity.RetentionPolicyKind](uuid.Must(uuid.NewV7())), Category: c, RetentionPeriodDays: days, Enabled: true}
}

func newJob(t *testing.T, s *fakeStore, opts retentionjob.Options) *retentionjob.Job {
	t.Helper()
	j, err := retentionjob.New(s, opts, &clock{now: time.Unix(1_700_000_000, 0)})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// A category is deleted in batches up to the cutoff of its period and recorded when done.
func TestSweepsInBatchesAndRecords(t *testing.T) {
	p := policy(retentionpolicy.CategorySessions, 30)
	s := &fakeStore{policies: []retentionpolicy.Policy{p}, rows: map[string]int{string(p.Category): 250}}
	j := newJob(t, s, retentionjob.Options{Batch: 100})
	if err := j.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(s.calls) != 3 || s.rows[string(p.Category)] != 0 {
		t.Errorf("calls = %d, rows left = %d, want 3 calls and none left", len(s.calls), s.rows[string(p.Category)])
	}
	for _, c := range s.calls {
		if c.limit != 100 {
			t.Errorf("call = %+v, want limit 100", c)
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
	j := newJob(t, s, retentionjob.Options{})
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
	j := newJob(t, s, retentionjob.Options{Batch: 100, MaxRows: 200})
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

// A category the store sweeps in part is deleted but not recorded as swept; so is a category
// whose rows cannot be deleted now.
func TestNotRecordedUnlessWhole(t *testing.T) {
	part, stuck := policy(retentionpolicy.CategoryLogs, 1), policy(retentionpolicy.CategorySessions, 1)
	s := &fakeStore{
		policies: []retentionpolicy.Policy{part, stuck},
		rows:     map[string]int{string(part.Category): 5},
		partial:  map[string]bool{string(part.Category): true},
		stuck:    map[string]bool{string(stuck.Category): true},
	}
	if err := newJob(t, s, retentionjob.Options{}).Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.rows[string(part.Category)] != 0 || len(s.swept) != 0 {
		t.Errorf("rows = %v, swept = %v, want the partial category deleted and nothing recorded", s.rows, s.swept)
	}
	if n := len(s.calls); n != 2 {
		t.Errorf("calls = %d, want 2: the stuck category is not asked again", n)
	}
}

// The batch shrinks to what the pass may still delete.
func TestMaxRowsShrinksTheBatch(t *testing.T) {
	p := policy(retentionpolicy.CategoryLogs, 1)
	s := &fakeStore{policies: []retentionpolicy.Policy{p}, rows: map[string]int{string(p.Category): 500}}
	if err := newJob(t, s, retentionjob.Options{Batch: 100, MaxRows: 250}).Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	var limits []int
	for _, c := range s.calls {
		limits = append(limits, c.limit)
	}
	if !slices.Equal(limits, []int{100, 100, 50}) {
		t.Errorf("limits = %v, want [100 100 50]", limits)
	}
}

// The rows a category deleted before it failed count against the rows of the pass.
func TestFailedCategoryCountsItsDeletedRows(t *testing.T) {
	failing, next := policy(retentionpolicy.CategoryLogs, 1), policy(retentionpolicy.CategoryLogin, 1)
	s := &fakeStore{
		policies: []retentionpolicy.Policy{failing, next},
		rows:     map[string]int{string(next.Category): 500},
		fail:     map[string]bool{string(failing.Category): true},
		failed:   map[string]int{string(failing.Category): 150},
	}
	if err := newJob(t, s, retentionjob.Options{Batch: 100, MaxRows: 200}).Once(t.Context()); err == nil {
		t.Fatal("Once() error = nil, want the failure")
	}
	if s.rows[string(next.Category)] != 450 {
		t.Errorf("rows left = %d, want 450: only the 50 rows still allowed are deleted", s.rows[string(next.Category)])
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
