package fairsharemachine_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	fairsharemachine "github.com/lablup/backend.ai/internal/worker/machines/fairshare"
)

func epoch() time.Time { return time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC) }

// clock returns at the first waits and cancels the context at the one after, so a job runs a fixed number of rounds.
type clock struct {
	cancel context.CancelFunc
	waits  int
	slept  []time.Duration
}

func (c *clock) Now() time.Time { return epoch() }

func (c *clock) After(d time.Duration) <-chan time.Time {
	c.slept = append(c.slept, d)
	ch := make(chan time.Time, 1)
	if len(c.slept) < c.waits {
		ch <- epoch()
		return ch
	}
	c.cancel()
	return ch
}

type observeStore struct {
	results []fairshare.Observation
	err     error
	calls   int
	limits  []int
}

func (s *observeStore) Observe(_ context.Context, now time.Time, limit int) (fairshare.Observation, error) {
	s.limits = append(s.limits, limit)
	i := s.calls
	s.calls++
	if s.err != nil {
		return fairshare.Observation{}, s.err
	}
	if i < len(s.results) {
		return s.results[i], nil
	}
	return fairshare.Observation{}, nil
}

func TestObserverRunsAgainWithoutWaitingWhenTheBatchIsFull(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	c := &clock{cancel: cancel, waits: 1}
	s := &observeStore{results: []fairshare.Observation{{Kernels: 3}, {Kernels: 1}}}
	o, err := fairsharemachine.NewObserver(s, c, fairsharemachine.Options{Interval: time.Minute, Batch: 3})
	require.NoError(t, err)
	require.NoError(t, o.Run(ctx))
	assert.Equal(t, 2, s.calls)
	assert.Equal(t, []time.Duration{time.Minute}, c.slept)
	assert.Equal(t, []int{3, 3}, s.limits)
}

func TestObserverKeepsRunningAfterAFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	c := &clock{cancel: cancel, waits: 2}
	s := &observeStore{err: errors.New("down")}
	o, err := fairsharemachine.NewObserver(s, c, fairsharemachine.Options{Interval: time.Minute, Batch: 3})
	require.NoError(t, err)
	require.NoError(t, o.Run(ctx))
	assert.Equal(t, 2, s.calls)
}

type calculateStore struct {
	groups []entity.ResourceGroupID
	fail   entity.ResourceGroupID
	done   []entity.ResourceGroupID
	times  []time.Time
}

func (s *calculateStore) ResourceGroups(context.Context) ([]entity.ResourceGroupID, error) {
	return s.groups, nil
}

func (s *calculateStore) Calculate(_ context.Context, id entity.ResourceGroupID, now time.Time) error {
	if id == s.fail {
		return errors.New("broken")
	}
	s.done, s.times = append(s.done, id), append(s.times, now)
	return nil
}

func TestCalculatorRunsEveryGroupAtTheTimeOfTheRound(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	c := &clock{cancel: cancel, waits: 1}
	a := entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))
	b := entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))
	d := entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))
	s := &calculateStore{groups: []entity.ResourceGroupID{a, b, d}, fail: b}
	calc, err := fairsharemachine.NewCalculator(s, c, fairsharemachine.Options{Interval: time.Minute})
	require.NoError(t, err)
	require.NoError(t, calc.Run(ctx))
	assert.Equal(t, []entity.ResourceGroupID{a, d}, s.done)
	assert.Equal(t, []time.Time{epoch(), epoch()}, s.times)
}

func TestOptionsAreChecked(t *testing.T) {
	_, err := fairsharemachine.NewObserver(&observeStore{}, &clock{}, fairsharemachine.Options{Interval: time.Minute})
	assert.Error(t, err)
	_, err = fairsharemachine.NewCalculator(&calculateStore{}, &clock{}, fairsharemachine.Options{})
	assert.Error(t, err)
	_, err = fairsharemachine.NewCalculator(nil, &clock{}, fairsharemachine.Options{Interval: time.Minute})
	assert.Error(t, err)
}
