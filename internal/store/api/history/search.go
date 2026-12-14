package historystore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch reads one page of the records of every target by offset, with the total, newest
// first (created_at, then id, descending). The gate and the read target are those of
// GlobalCursorSearch. A record created within the settle window is read as well: an offset
// page is not a position in a stream.
func (s *Store) GlobalSearch(ctx context.Context, in history.SearchInput) (query.Result[history.Record], error) {
	return pipeline.Read(ctx, s.env, offsetRead{s: s, in: in})
}

// ScopedSearch reads one page of the records of one target by offset, with the total. The
// gate is that of ScopedCursorSearch.
func (s *Store) ScopedSearch(ctx context.Context, in history.ScopedSearchInput) (query.Result[history.Record], error) {
	if err := in.Target.Validate(); err != nil {
		return query.Result[history.Record]{}, err
	}
	return pipeline.Read(ctx, s.env, offsetRead{s: s, in: in.SearchInput, target: &in.Target})
}

// offsetRead is the read of GlobalSearch, and of ScopedSearch when target is set.
type offsetRead struct {
	s      *Store
	in     history.SearchInput
	target *history.Target
}

func (r offsetRead) Requirement() rbac.Requirement { return requirementOf(r.target) }

func (offsetRead) ReadTarget() db.ReadTarget { return db.ReadStandbyPermissionOnly }

func (r offsetRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[history.Record], error) {
	return r.s.offsetPage(ctx, tx, r.in, condOf(r.target))
}

// cursorRead is the read of GlobalCursorSearch, and of ScopedCursorSearch when target is set.
type cursorRead struct {
	s      *Store
	in     history.CursorSearchInput
	target *history.Target
}

func (r cursorRead) Requirement() rbac.Requirement { return requirementOf(r.target) }

func (cursorRead) ReadTarget() db.ReadTarget { return db.ReadStandbyPermissionOnly }

func (r cursorRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (history.CursorPage, error) {
	return r.s.page(ctx, tx, r.in, condOf(r.target))
}

// requirementOf is the global READ of the records, or for a target the READ of the target,
// which the global READ of the records passes as well, so the records of a purged target are
// read through it.
func requirementOf(target *history.Target) rbac.Requirement {
	if target == nil {
		return rbac.GlobalRequirement{Op: history.SearchOperation()}
	}
	return rbac.FieldRequirement{
		Owners: []rbac.SingleRequirement{{Op: history.ScopedSearchOperation(target.Type), ID: target.Runtime()}},
		Global: history.SearchOperation(),
	}
}

// condOf is the condition of the records of the target, or none.
func condOf(target *history.Target) search.Cond {
	if target == nil {
		return search.Cond{}
	}
	return targetCond(*target)
}

func (s *Store) offsetPage(ctx context.Context, conn search.DB, in history.SearchInput, fixed search.Cond) (query.Result[history.Record], error) {
	return s.searcher.Global(ctx, conn, search.Query{
		Where: search.And(fixed, s.filterCond(in.Filter)), Page: in.Page, Columns: searchColumns(), Skip: in.Skip,
	})
}

// GlobalCursorSearch reads the records of every target after a cursor, newest first. The caller
// needs the global READ of the records (a superadmin, a monitor, or a role that governs the
// global scope). It reads from the standby when the standby replayed the permission position
// of the request (BEP-1094). A read records no audit entry.
func (s *Store) GlobalCursorSearch(ctx context.Context, in history.CursorSearchInput) (history.CursorPage, error) {
	return pipeline.Read(ctx, s.env, cursorRead{s: s, in: in})
}

// ScopedCursorSearch reads the records of one target after a cursor, newest first. The caller
// needs the READ of the target; the global READ of the records passes as well, so the
// records of a target that was purged are read through it. A caller that passes neither
// gets InvalidInput whether the target exists or not. The read target is as GlobalSearch's.
func (s *Store) ScopedCursorSearch(ctx context.Context, in history.ScopedCursorSearchInput) (history.CursorPage, error) {
	if err := in.Target.Validate(); err != nil {
		return history.CursorPage{}, err
	}
	return pipeline.Read(ctx, s.env, cursorRead{s: s, in: in.CursorSearchInput, target: &in.Target})
}

func (s *Store) page(ctx context.Context, conn search.DB, in history.CursorSearchInput, fixed search.Cond) (history.CursorPage, error) {
	q := search.CursorQuery{
		Where:   search.And(fixed, s.filterCond(in.Filter)),
		Limit:   in.Limit,
		Columns: searchColumns(),
		Skip:    in.Skip,
	}
	if in.After != nil {
		c, err := s.spec.ParseCursor(*in.After)
		if err != nil {
			return history.CursorPage{}, err
		}
		q.After = &c
	}
	res, err := s.searcher.GlobalCursor(ctx, conn, q)
	if err != nil {
		return history.CursorPage{}, err
	}
	page := history.CursorPage{Items: make([]history.Item, len(res.Cursors)), HasNext: res.HasNext}
	for i, c := range res.Cursors {
		page.Items[i].Cursor = c.String()
		if i < len(res.Items) {
			page.Items[i].Record = res.Items[i]
		}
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
		actorType          string
		createdAt, updated time.Time
	)
	err := r.Scan(&id, &targetType, &rec.TargetID, &category, &rec.FromState, &rec.ToState,
		&actorType, &rec.ActorID, &rec.Phase, &result, &rec.ErrorCode, &rec.Message,
		&attempts, &createdAt, &updated)
	if err != nil {
		return history.Record{}, err
	}
	rec.ActorType = history.ActorType(actorType)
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
		cs = append(cs, uuidCond(schema.TransitionHistoryTargetID, *f.TargetID))
	}
	if f.Category != nil {
		cs = append(cs, enumCond(schema.TransitionHistoryCategory, f.Category))
	}
	if f.FromState != nil {
		cs = append(cs, search.Match(schema.TransitionHistoryFromState, *f.FromState))
	}
	if f.ToState != nil {
		cs = append(cs, search.Match(schema.TransitionHistoryToState, *f.ToState))
	}
	if f.ActorType != nil {
		cs = append(cs, enumCond(schema.TransitionHistoryActorType, f.ActorType))
	}
	if f.ActorID != nil {
		cs = append(cs, uuidCond(schema.TransitionHistoryActorID, *f.ActorID))
	}
	if f.Result != nil {
		cs = append(cs, enumCond(schema.TransitionHistoryResult, f.Result))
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

// enumCond turns an enum filter on a string column that is never NULL into a condition.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T]) search.Cond {
	eq := func(v T) search.Cond { return search.Eq(col, string(v)) }
	anyOf := func(vs []T) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = eq(v)
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, eq(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(eq(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(f.NotIn)))
	}
	if len(cs) == 0 {
		// A filter with no operator is rejected, as an empty string filter is.
		return search.Or()
	}
	return search.And(cs...)
}

// uuidCond turns a UUID filter on a uuid column into a condition. A row whose column is
// NULL (the actor id of a worker) matches no condition, a not condition included.
func uuidCond(col schema.Col[uuid.UUID], f query.UUIDFilter) search.Cond {
	eq := func(v uuid.UUID) search.Cond { return search.Eq(col, v) }
	anyOf := func(vs []uuid.UUID) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = eq(v)
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, eq(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(eq(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(f.NotIn)))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}
