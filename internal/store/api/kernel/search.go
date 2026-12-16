package kernelstore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/kernel"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Search reads one page of every kernel. The caller needs the global READ of the sessions. A
// read records no audit entry.
func (s *Store) Search(ctx context.Context, in kernel.SearchInput) (query.Result[session.Kernel], error) {
	return pipeline.Read(ctx, s.env, globalRead{s: s, in: in})
}

type globalRead struct {
	s  *Store
	in kernel.SearchInput
}

func (globalRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: kernel.SearchOperation()}
}

func (globalRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r globalRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[session.Kernel], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[session.Kernel]{}, err
	}
	ids, err := r.s.searcher.Global(ctx, tx, q)
	if err != nil {
		return query.Result[session.Kernel]{}, err
	}
	return r.s.fill(ctx, tx, ids)
}

// SearchOfAgent reads one page of the kernels that run on the agents. The caller needs the READ
// of the sessions in the scope of each agent. A read records no audit entry.
func (s *Store) SearchOfAgent(ctx context.Context, agents []entity.AgentID, in kernel.SearchInput) (query.Result[session.Kernel], error) {
	return pipeline.Read(ctx, s.env, agentRead{s: s, agents: agents, in: in})
}

type agentRead struct {
	s      *Store
	agents []entity.AgentID
	in     kernel.SearchInput
}

func (r agentRead) scopes() []entity.RuntimeID {
	out := make([]entity.RuntimeID, len(r.agents))
	for i, a := range r.agents {
		out[i] = a.Runtime()
	}
	return out
}

func (r agentRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: kernel.SearchOfAgentOperation(), Scopes: r.scopes()}
}

func (agentRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r agentRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[session.Kernel], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[session.Kernel]{}, err
	}
	ids, err := r.s.searcher.Scoped(ctx, tx, g.Scopes, q)
	if err != nil {
		return query.Result[session.Kernel]{}, err
	}
	return r.s.fill(ctx, tx, ids)
}

func (s *Store) searchQuery(in kernel.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	where := filterCond(in.Filter)
	if !in.Filter.HasState() {
		where = search.And(where, search.Eq(schema.KernelsIsCurrent, true))
	}
	return search.Query{
		Where: where, Order: order, Page: in.Page, Skip: in.Skip,
		Columns: []schema.AnyCol{schema.KernelsID},
	}, nil
}

// fill reads the kernels of one page of ids, in the order of the page.
func (s *Store) fill(ctx context.Context, tx pgx.Tx, ids query.Result[uuid.UUID]) (query.Result[session.Kernel], error) {
	out := query.Result[session.Kernel]{Total: ids.Total, HasNext: ids.HasNext, HasPrevious: ids.HasPrevious}
	if len(ids.Items) == 0 {
		return out, nil
	}
	rows, err := s.q.ListKernelsByID(ctx, tx, ids.Items)
	if err != nil {
		return out, db.TranslateError(err, kernel.Type(), errcode.Search)
	}
	byID := make(map[uuid.UUID]session.Kernel, len(rows))
	for _, r := range rows {
		k := session.Kernel{
			ID: entity.NewFieldID[entity.KernelKind](r.ID), SessionID: r.SessionID,
			KernelGroupID: entity.NewFieldID[entity.KernelGroupKind](r.KernelGroupID), ClusterRole: r.Role,
			ClusterIdx: r.ClusterIdx, LocalRank: r.LocalRank, ClusterHostname: r.ClusterHostname, AgentID: r.AgentID,
			IsCurrent: r.IsCurrent, State: r.State, StateChangedAt: r.StateChangedAt.Time, Result: session.Result(r.Result),
			CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
		}
		if r.ExitCode.Valid {
			k.ExitCode = &r.ExitCode.Int32
		}
		if r.StartedAt.Valid {
			k.StartedAt = &r.StartedAt.Time
		}
		if r.TerminatedAt.Valid {
			k.TerminatedAt = &r.TerminatedAt.Time
		}
		byID[r.ID] = k
	}
	out.Items = make([]session.Kernel, 0, len(ids.Items))
	for _, id := range ids.Items {
		if k, ok := byID[id]; ok {
			out.Items = append(out.Items, k)
		}
	}
	return out, nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f kernel.Filter) search.Cond {
	var cs []search.Cond
	if f.ID != nil {
		cs = append(cs, uuidCond(schema.KernelsID, *f.ID, false, plain))
	}
	if f.SessionID != nil {
		cs = append(cs, uuidCond(schema.KernelsSessionID, *f.SessionID, false, entity.NewID[entity.SessionKind]))
	}
	if f.KernelGroupID != nil {
		cs = append(cs, uuidCond(schema.KernelsKernelGroupID, *f.KernelGroupID, false, plain))
	}
	if f.AgentID != nil {
		cs = append(cs, nullableAgentCond(*f.AgentID))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.KernelsState, *f.State))
	}
	if f.Result != nil {
		cs = append(cs, enumCond(schema.KernelsResult, *f.Result))
	}
	for _, t := range []struct {
		col      schema.Col[time.Time]
		f        *query.TimeFilter
		nullable bool
	}{
		{schema.KernelsCreatedAt, f.CreatedAt, false}, {schema.KernelsStartedAt, f.StartedAt, true},
		{schema.KernelsTerminatedAt, f.TerminatedAt, true},
	} {
		if t.f != nil {
			cs = append(cs, timeCond(t.col, *t.f, t.nullable))
		}
	}
	if f.And != nil {
		cs = append(cs, search.And(filterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(filterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func filterConds(fs []kernel.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

func plain(id uuid.UUID) uuid.UUID { return id }

func nullableAgentCond(f query.UUIDFilter) search.Cond {
	return uuidCond(schema.KernelsAgentID, f, true, entity.NewID[entity.AgentKind])
}

// enumCond turns an enum filter on col into a condition.
func enumCond(col schema.Col[string], f query.EnumFilter[string]) search.Cond {
	anyOf := func(vs []string) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = search.Eq(col, v)
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, *f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, *f.NotEquals)))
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

// timeCond turns a time filter on col into a condition. The NotEquals of a column that may be
// NULL matches its NULL rows too.
func timeCond(col schema.Col[time.Time], f query.TimeFilter, nullable bool) search.Cond {
	if !nullable || f.NotEquals == nil {
		return search.Time(col, f)
	}
	not := search.NotOrNull(col, search.Time(col, query.TimeFilter{Equals: f.NotEquals}))
	f.NotEquals = nil
	if f == (query.TimeFilter{}) {
		return not
	}
	return search.And(search.Time(col, f), not)
}

// uuidCond turns a UUID filter on a typed id column into a condition. The not operators of a
// column that may be NULL match its NULL rows too.
func uuidCond[T comparable](col schema.Col[T], f query.UUIDFilter, nullable bool, wrap func(uuid.UUID) T) search.Cond {
	not := func(c search.Cond) search.Cond {
		if nullable {
			return search.NotOrNull(col, c)
		}
		return search.Not(c)
	}
	anyOf := func(ids []uuid.UUID) search.Cond {
		cs := make([]search.Cond, len(ids))
		for i, id := range ids {
			cs[i] = search.Eq(col, wrap(id))
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, wrap(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, not(search.Eq(col, wrap(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, not(anyOf(f.NotIn)))
	}
	return search.And(cs...)
}
