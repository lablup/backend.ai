package historystore

import (
	"cmp"
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/history/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// An observation row of runtime_observations is shown as a record of the category
// observed_state: the state it observed is to_state, the observation before it of the same
// external object is from_state, and it has no actor, phase or error. A search reads
// transition_history and runtime_observations in the same order (created_at, then id,
// descending) and merges the two.

// observation is a record read from runtime_observations. ObjectID names the external object,
// which the previous observation is found by.
type observation struct {
	Record   history.Record
	ObjectID uuid.UUID
}

// observationColumns are the columns observationScanner reads, in order.
func observationColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.RuntimeObservationsID, schema.RuntimeObservationsTargetType, schema.RuntimeObservationsTargetID,
		schema.RuntimeObservationsRuntimeObjectID, schema.RuntimeObservationsObservedState,
		schema.RuntimeObservationsCreatedAt,
	}
}

type observationScanner struct{}

func (observationScanner) Scan(r search.Row) (observation, error) {
	var (
		o          observation
		id         uuid.UUID
		targetType string
	)
	rec := &o.Record
	if err := r.Scan(&id, &targetType, &rec.TargetID, &o.ObjectID, &rec.ToState, &rec.CreatedAt); err != nil {
		return observation{}, err
	}
	rec.ID = entity.NewFieldID[entity.TransitionHistoryKind](id)
	rec.TargetType = entity.Type(targetType)
	rec.Category = history.CategoryObservedState
	rec.Result = history.ResultSuccess
	rec.Attempts = 1
	rec.UpdatedAt = rec.CreatedAt
	return o, nil
}

// obsTargetCond matches the observations of the target.
func obsTargetCond(t history.Target) search.Cond {
	return search.And(
		search.Eq(schema.RuntimeObservationsTargetType, string(t.Type)),
		search.Eq(schema.RuntimeObservationsTargetID, t.ID),
	)
}

func obsCondOf(targets []history.Target) search.Cond {
	if targets == nil {
		return search.Cond{}
	}
	conds := make([]search.Cond, len(targets))
	for i, t := range targets {
		conds[i] = obsTargetCond(t)
	}
	return search.Or(conds...)
}

// constCond is the condition that holds for every observation, or for none. target_id is
// never the nil uuid.
func constCond(holds bool) search.Cond {
	c := search.Eq(schema.RuntimeObservationsTargetID, uuid.Nil)
	if holds {
		return search.Not(c)
	}
	return c
}

// enumHolds evaluates an enum filter on the value every observation has. A filter with no
// operator is invalid, as it is on transition_history.
func enumHolds[T comparable](f *query.EnumFilter[T], v T) search.Cond {
	if f.Equals == nil && f.NotEquals == nil && f.In == nil && f.NotIn == nil {
		return search.Or()
	}
	return constCond(enumAccepts(f, v))
}

// enumAccepts tells whether the filter accepts v.
func enumAccepts[T comparable](f *query.EnumFilter[T], v T) bool {
	ok := f.Equals == nil || *f.Equals == v
	if f.NotEquals != nil && *f.NotEquals == v {
		ok = false
	}
	if f.In != nil && !slices.Contains(f.In, v) {
		ok = false
	}
	if f.NotIn != nil && slices.Contains(f.NotIn, v) {
		ok = false
	}
	return ok
}

// tables tells which tables the top level category condition of f can match: the
// observations when it accepts observed_state, transition_history when it accepts any
// other category. A condition it cannot tell (none, or one inside and, or, not) reads both.
func tables(f history.Filter) (main, obs bool) {
	c := f.Category
	if c == nil {
		return true, true
	}
	obs = enumAccepts(c, history.CategoryObservedState)
	main = true
	if c.Equals != nil && *c.Equals == history.CategoryObservedState {
		main = false
	}
	if c.In != nil && !slices.ContainsFunc(c.In, func(v history.Category) bool { return v != history.CategoryObservedState }) {
		main = false
	}
	return main, obs
}

// observationCond is the filter on the observations. The category and the result are the
// constants of an observation. A condition on the actor, which an observation does not have,
// holds for none. A condition on from_state holds for none either: it is the state of the
// previous observation, which is not a column.
func observationCond(f history.Filter) search.Cond {
	var cs []search.Cond
	if f.TargetType != nil {
		cs = append(cs, search.Match(schema.RuntimeObservationsTargetType, *f.TargetType))
	}
	if f.TargetID != nil {
		cs = append(cs, uuidCond(schema.RuntimeObservationsTargetID, *f.TargetID))
	}
	if f.Category != nil {
		cs = append(cs, enumHolds(f.Category, history.CategoryObservedState))
	}
	if f.FromState != nil || f.ActorType != nil || f.ActorID != nil {
		cs = append(cs, constCond(false))
	}
	if f.ToState != nil {
		cs = append(cs, search.Match(schema.RuntimeObservationsObservedState, *f.ToState))
	}
	if f.Result != nil {
		cs = append(cs, enumHolds(f.Result, history.ResultSuccess))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.RuntimeObservationsCreatedAt, *f.CreatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(observationConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(observationConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(observationConds(f.Not)...)))
	}
	return search.And(cs...)
}

func observationConds(fs []history.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = observationCond(f)
	}
	return out
}

// newer orders two records newest first: created_at, then id, descending.
func newer(a, b history.Record) int {
	if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
		return c
	}
	return cmp.Compare(b.ID.UUID().String(), a.ID.UUID().String())
}

// withPrevious sets from_state of the observations of records, which are the records of
// observed_state that came from observations (objects, by id).
func (s *Store) withPrevious(ctx context.Context, conn sqlgen.DBTX, records []history.Record) error {
	var ids []uuid.UUID
	for _, r := range records {
		if r.Category == history.CategoryObservedState {
			ids = append(ids, r.ID.UUID())
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.q.PreviousObservedStates(ctx, conn, ids)
	if err != nil {
		return err
	}
	from := make(map[uuid.UUID]string, len(rows))
	for _, r := range rows {
		from[r.ID] = r.FromState
	}
	for i, r := range records {
		if r.Category != history.CategoryObservedState {
			continue
		}
		if v := from[r.ID.UUID()]; v != "" {
			records[i].FromState = &v
		}
	}
	return nil
}
