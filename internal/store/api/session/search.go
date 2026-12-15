package sessionstore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ScopedSearch searches the sessions of the projects and users in scopes. The caller needs the
// READ of the sessions in every scope. A read records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []session.Scope, in session.SearchInput) (query.Result[session.Session], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedRead{s: s, scopes: scopes, in: in})
}

// MySearch searches the sessions of the acting user.
func (s *Store) MySearch(ctx context.Context, in session.SearchInput) (query.Result[session.Session], error) {
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return query.Result[session.Session]{}, errcode.NewEntity(session.Type(), errcode.Search, errcode.Unauthorized)
	}
	return s.ScopedSearch(ctx, []session.Scope{session.UserScope(user.ID)}, in)
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s      *Store
	scopes []session.Scope
	in     session.SearchInput
}

func (r scopedRead) ids() []entity.RuntimeID {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return ids
}

func (r scopedRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: session.ScopedSearchOperation(), Scopes: r.ids()}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[session.Session], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[session.Session]{}, err
	}
	return r.s.searcher.Scoped(ctx, tx, g.Scopes, q)
}

func (s *Store) searchQuery(in session.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: s.filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func (s *Store) filterCond(f session.Filter) search.Cond {
	var cs []search.Cond
	add := func(c search.Cond) { cs = append(cs, c) }
	if f.EntityID != nil {
		add(uuidCond(schema.SessionsID, *f.EntityID))
	}
	if f.Name != nil {
		add(search.Match(schema.SessionsName, *f.Name))
	}
	if f.Kind != nil {
		add(enumCond(schema.SessionsSessionType, f.Kind, false))
	}
	if f.IsPreemptible != nil {
		add(search.Eq(schema.SessionsIsPreemptible, *f.IsPreemptible))
	}
	if f.Tag != nil {
		add(search.Match(schema.SessionsTag, *f.Tag))
	}
	if f.State != nil {
		add(enumCond(schema.SessionsState, f.State, false))
	}
	if f.DesiredState != nil {
		add(enumCond(schema.SessionsDesiredState, f.DesiredState, false))
	}
	if f.Result != nil {
		add(enumCond(schema.SessionsResult, f.Result, false))
	}
	if f.NetworkType != nil {
		add(enumCond(schema.SessionsNetworkType, f.NetworkType, true))
	}
	if f.NetworkID != nil {
		add(uuidCond(schema.SessionsNetworkID, *f.NetworkID))
	}
	if f.ProjectID != nil {
		add(uuidCond(schema.SessionsProjectID, *f.ProjectID))
	}
	if f.UserID != nil {
		add(uuidCond(schema.SessionsUserID, *f.UserID))
	}
	if f.ResourceGroupID != nil {
		add(uuidCond(schema.SessionsResourceGroupID, *f.ResourceGroupID))
	}
	if f.SessionGroupID != nil {
		add(uuidCond(schema.SessionsSessionGroupID, *f.SessionGroupID))
	}
	if f.ReplicaID != nil {
		add(plainUUIDCond(schema.SessionsReplicaID, *f.ReplicaID))
	}
	for _, t := range []struct {
		col schema.Col[time.Time]
		f   *query.TimeFilter
	}{
		{schema.SessionsRequestedStartsAt, f.RequestedStartsAt}, {schema.SessionsStartedAt, f.StartedAt},
		{schema.SessionsTerminatedAt, f.TerminatedAt}, {schema.SessionsCreatedAt, f.CreatedAt},
		{schema.SessionsUpdatedAt, f.UpdatedAt},
	} {
		if t.f != nil {
			add(search.Time(t.col, *t.f))
		}
	}
	if f.Labels != nil {
		add(search.Labels(session.Type(), *f.Labels))
	}
	if f.And != nil {
		add(search.And(s.filterConds(f.And)...))
	}
	if f.Or != nil {
		add(search.Or(s.filterConds(f.Or)...))
	}
	if f.Not != nil {
		add(search.Not(search.Or(s.filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func (s *Store) filterConds(fs []session.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = s.filterCond(f)
	}
	return out
}

// enumCond turns an enum filter on col into a condition. A column that may be NULL matches a
// not condition on its NULL rows too.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, notEnum(col, search.Eq(col, string(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, enumAnyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, notEnum(col, enumAnyOf(col, f.NotIn), nullable))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

func enumAnyOf[T ~string](col schema.Col[string], vs []T) search.Cond {
	cs := make([]search.Cond, len(vs))
	for i, v := range vs {
		cs[i] = search.Eq(col, string(v))
	}
	return search.Or(cs...)
}

func notEnum(col schema.Col[string], c search.Cond, nullable bool) search.Cond {
	if nullable {
		return search.Or(search.IsNull(col), search.Not(c))
	}
	return search.Not(c)
}

// uuidCond turns a UUID filter on a typed id column into a condition.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	return uuidCondOf(col, f, entity.NewID[K])
}

// plainUUIDCond turns a UUID filter on a uuid column into a condition.
func plainUUIDCond(col schema.Col[uuid.UUID], f query.UUIDFilter) search.Cond {
	return uuidCondOf(col, f, func(id uuid.UUID) uuid.UUID { return id })
}

func uuidCondOf[T comparable](col schema.Col[T], f query.UUIDFilter, wrap func(uuid.UUID) T) search.Cond {
	anyOf := func(ids []uuid.UUID) []search.Cond {
		out := make([]search.Cond, len(ids))
		for i, id := range ids {
			out[i] = search.Eq(col, wrap(id))
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, wrap(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, wrap(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(anyOf(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(anyOf(f.NotIn)...)))
	}
	return search.And(cs...)
}
