package historystore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
	"github.com/lablup/backend.ai/internal/store/postgres/search"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
)

// AdminSearch reads the records of every target after a cursor, newest first. The caller
// needs the global READ of the records (a superadmin, a monitor, or a role that governs the
// global scope). It reads from the standby when the standby replayed the permission position
// of the request (BEP-1094). A read records no audit entry.
func (s *Store) AdminSearch(ctx context.Context, in history.SearchInput) (history.CursorPage, error) {
	return operate.ReadGlobal(ctx, s.env, operate.GlobalReadCall[history.CursorPage]{
		Op:   history.SearchOperation(),
		Read: postgres.ReadStandbyPermissionOnly,
		Body: func(ctx context.Context, tx pgx.Tx) (history.CursorPage, error) {
			return s.page(ctx, tx, in, search.Cond{})
		},
	})
}

// ScopedSearch reads the records of one target after a cursor, newest first. The caller
// needs the READ of the target; the global READ of the records passes as well, so the
// records of a target that was purged are read through it. A caller that passes neither
// gets InvalidInput whether the target exists or not. The read target is as AdminSearch's.
func (s *Store) ScopedSearch(ctx context.Context, in history.ScopedSearchInput) (history.CursorPage, error) {
	if err := in.Target.Validate(); err != nil {
		return history.CursorPage{}, err
	}
	return operate.ReadField(ctx, s.env, operate.FieldReadCall[history.CursorPage]{
		Op:     history.ScopedSearchOperation(in.Target.Type),
		Global: history.SearchOperation(),
		Target: in.Target.Runtime(),
		Read:   postgres.ReadStandbyPermissionOnly,
		Body: func(ctx context.Context, tx pgx.Tx) (history.CursorPage, error) {
			return s.page(ctx, tx, in.SearchInput, targetCond(in.Target))
		},
	})
}

func (s *Store) page(ctx context.Context, db search.DB, in history.SearchInput, fixed search.Cond) (history.CursorPage, error) {
	q := search.CursorQuery{
		Where:   search.And(fixed, s.filterCond(in.Filter)),
		Limit:   in.Limit,
		Columns: searchColumns(),
	}
	if in.After != nil {
		c, err := s.spec.ParseCursor(*in.After)
		if err != nil {
			return history.CursorPage{}, err
		}
		q.After = &c
	}
	res, err := s.searcher.AdminCursor(ctx, db, q)
	if err != nil {
		return history.CursorPage{}, err
	}
	page := history.CursorPage{Items: make([]history.Item, len(res.Items)), HasNext: res.HasNext}
	for i, r := range res.Items {
		cursor := search.Cursor{CreatedAt: r.CreatedAt, ID: r.ID.UUID()}
		page.Items[i] = history.Item{Record: r, Cursor: cursor.String()}
	}
	return page, nil
}

// targetCond matches the records of the target.
func targetCond(t history.Target) search.Cond {
	return search.And(
		search.Eq(schema.TransitionHistoryTargetType, string(t.Type)),
		search.Eq(schema.TransitionHistoryTargetID, t.ID),
	)
}

// searchColumns are the columns scanRecord reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.TransitionHistoryID, schema.TransitionHistoryTargetType, schema.TransitionHistoryTargetID,
		schema.TransitionHistoryCategory, schema.TransitionHistoryFromState, schema.TransitionHistoryToState,
		schema.TransitionHistoryActorType, schema.TransitionHistoryActorID, schema.TransitionHistoryPhase,
		schema.TransitionHistoryResult, schema.TransitionHistoryErrorCode, schema.TransitionHistoryMessage,
		schema.TransitionHistoryAttempts, schema.TransitionHistoryCreatedAt, schema.TransitionHistoryUpdatedAt,
	}
}

func scanRecord(r search.Row) (history.Record, error) {
	var (
		rec                history.Record
		id                 uuid.UUID
		targetType         string
		category, result   string
		attempts           int32
		actorType          *string
		actorID            *uuid.UUID
		createdAt, updated time.Time
	)
	err := r.Scan(&id, &targetType, &rec.TargetID, &category, &rec.FromState, &rec.ToState,
		&actorType, &actorID, &rec.Phase, &result, &rec.ErrorCode, &rec.Message,
		&attempts, &createdAt, &updated)
	if err != nil {
		return history.Record{}, err
	}
	if actorType != nil && history.ActorType(*actorType) == history.ActorUser && actorID != nil {
		rec.Actor = &history.Actor{Type: history.ActorUser, ID: *actorID}
	}
	rec.ID = entity.NewFieldID[entity.TransitionHistoryKind](id)
	rec.TargetType = entity.Type(targetType)
	rec.Category = history.Category(category)
	rec.Result = history.Result(result)
	rec.Attempts = int(attempts)
	rec.CreatedAt, rec.UpdatedAt = createdAt, updated
	return rec, nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func (s *Store) filterCond(f history.Filter) search.Cond {
	var cs []search.Cond
	if f.TargetType != nil {
		cs = append(cs, search.Match(schema.TransitionHistoryTargetType, *f.TargetType))
	}
	if f.TargetID != nil {
		cs = append(cs, uuidCond(schema.TransitionHistoryTargetID, *f.TargetID, false))
	}
	if f.Category != nil {
		cs = append(cs, enumCond(schema.TransitionHistoryCategory, f.Category, false))
	}
	if f.FromState != nil {
		cs = append(cs, search.Match(schema.TransitionHistoryFromState, *f.FromState))
	}
	if f.ToState != nil {
		cs = append(cs, search.Match(schema.TransitionHistoryToState, *f.ToState))
	}
	if f.Actor != nil {
		cs = append(cs, actorCond(*f.Actor))
	}
	if f.Result != nil {
		cs = append(cs, enumCond(schema.TransitionHistoryResult, f.Result, false))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.TransitionHistoryCreatedAt, *f.CreatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(s.filterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(s.filterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(s.filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func (s *Store) filterConds(fs []history.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = s.filterCond(f)
	}
	return out
}

// actorCond turns an actor filter into a condition on the actor columns. A record has an
// actor when actor_type is user, so a record changed by a worker or with no actor type is a
// record with no actor, which only a negative operator matches. A filter with no condition
// is rejected, as an empty string filter is.
func actorCond(f history.ActorFilter) search.Cond {
	var cs []search.Cond
	if f.Type != nil {
		cs = append(cs, enumCond(schema.TransitionHistoryActorType, f.Type, true))
	}
	if f.ID != nil {
		cs = append(cs, uuidCond(schema.TransitionHistoryActorID, *f.ID, true))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

// enumCond turns an enum filter on a string column into a condition. A column that may be
// NULL (nullable) matches a not condition on its NULL rows too, as NULL is not any value.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
	eq := func(v T) search.Cond { return search.Eq(col, string(v)) }
	anyOf := func(vs []T) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = eq(v)
		}
		return search.Or(cs...)
	}
	not := func(c search.Cond) search.Cond {
		if nullable {
			return search.Or(search.IsNull(col), search.Not(c))
		}
		return search.Not(c)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, eq(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, not(eq(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, not(anyOf(f.NotIn)))
	}
	if len(cs) == 0 {
		// A filter with no operator is rejected, as an empty string filter is.
		return search.Or()
	}
	return search.And(cs...)
}

// uuidCond turns a UUID filter on a uuid column into a condition. A column that may be NULL
// (nullable) matches a not condition on its NULL rows too, as NULL is not any value.
func uuidCond(col schema.Col[uuid.UUID], f query.UUIDFilter, nullable bool) search.Cond {
	eq := func(v uuid.UUID) search.Cond { return search.Eq(col, v) }
	anyOf := func(vs []uuid.UUID) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = eq(v)
		}
		return search.Or(cs...)
	}
	not := func(c search.Cond) search.Cond {
		if nullable {
			return search.Or(search.IsNull(col), search.Not(c))
		}
		return search.Not(c)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, eq(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, not(eq(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, not(anyOf(f.NotIn)))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}
