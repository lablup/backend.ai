package systemsessionenvironstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/systemsessionenviron"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the whole table (a superadmin). It reads from the standby when the
// standby replayed the write positions of the request (BEP-1094). A read records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in systemsessionenviron.SearchInput) (query.Result[systemsessionenviron.SystemSessionEnviron], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// ScopedSearch searches the environs of domains and projects. The caller needs the READ of
// every scope. A read records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []systemsessionenviron.Scope, in systemsessionenviron.SearchInput) (query.Result[systemsessionenviron.SystemSessionEnviron], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedRead{s: s, scopes: scopes, in: in})
}

// PublicSearch searches the public environs for an account that may read in the public scope.
func (s *Store) PublicSearch(ctx context.Context, in systemsessionenviron.SearchInput) (query.Result[systemsessionenviron.SystemSessionEnviron], error) {
	return pipeline.Read(ctx, s.std.Pipeline, publicRead{s: s, in: in})
}

type scopedRead struct {
	s      *Store
	scopes []systemsessionenviron.Scope
	in     systemsessionenviron.SearchInput
}

func (r scopedRead) ids() []entity.RuntimeID {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return ids
}

func (r scopedRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: systemsessionenviron.ScopedSearchOperation(), Scopes: r.ids()}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[systemsessionenviron.SystemSessionEnviron], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[systemsessionenviron.SystemSessionEnviron]{}, err
	}
	q.Where = search.And(q.Where, scopeTypesCond(r.ids()))
	return r.s.searcher.Scoped(ctx, tx, r.ids(), q)
}

// scopeTypesCond holds for the scope types of the scopes, the first column of the index of the
// scope: scope_id alone matches the rows of every type.
func scopeTypesCond(scopes []entity.RuntimeID) search.Cond {
	var cs []search.Cond
	seen := make(map[entity.Type]bool, len(scopes))
	for _, sc := range scopes {
		if !seen[sc.Type] {
			seen[sc.Type] = true
			cs = append(cs, search.Eq(schema.SystemSessionEnvironScopeType, string(sc.Type)))
		}
	}
	return search.Or(cs...)
}

type publicRead struct {
	s  *Store
	in systemsessionenviron.SearchInput
}

func (r publicRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: systemsessionenviron.PublicSearchOperation(), Scopes: []entity.RuntimeID{r.s.public}}
}

func (publicRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r publicRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[systemsessionenviron.SystemSessionEnviron], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[systemsessionenviron.SystemSessionEnviron]{}, err
	}
	q.Where = search.And(q.Where, search.Eq(schema.SystemSessionEnvironScopeType, globalScope), search.Eq(schema.SystemSessionEnvironScopeID, r.s.public.UUID))
	return r.s.searcher.Global(ctx, tx, q)
}

// searchQuery is the query of the input. A filter with no state condition reads the ready rows.
func (s *Store) searchQuery(in systemsessionenviron.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	where := filterCond(in.Filter)
	if !in.Filter.HasState() {
		where = search.And(where, search.Eq(schema.SystemSessionEnvironState, string(lifecycle.StateReady)))
	}
	return search.Query{Where: where, Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f systemsessionenviron.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.SystemSessionEnvironID, *f.EntityID))
	}
	if f.Key != nil {
		cs = append(cs, search.Match(schema.SystemSessionEnvironKey, *f.Key))
	}
	if f.ValueSource != nil {
		cs = append(cs, search.Match(schema.SystemSessionEnvironValueSource, *f.ValueSource))
	}
	if f.ScopeType != nil {
		cs = append(cs, scopeTypeCond(*f.ScopeType))
	}
	if f.ScopeID != nil {
		cs = append(cs, rawUUIDCond(schema.SystemSessionEnvironScopeID, *f.ScopeID))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.SystemSessionEnvironState, *f.State, func(v lifecycle.State) string { return string(v) }))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.SystemSessionEnvironCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.SystemSessionEnvironUpdatedAt, *f.UpdatedAt))
	}
	if f.DeletedAt != nil {
		cs = append(cs, deletedAtCond(*f.DeletedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(systemsessionenviron.Type(), *f.Labels))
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

func filterConds(fs []systemsessionenviron.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// storedScope is the scope_type the database stores for a scope type of the API.
func storedScope(t systemsessionenviron.ScopeType) string {
	if t == systemsessionenviron.ScopePublic {
		return globalScope
	}
	return string(t)
}

func scopeTypeCond(f query.EnumFilter[systemsessionenviron.ScopeType]) search.Cond {
	return enumCond(schema.SystemSessionEnvironScopeType, f, storedScope)
}

// deletedAtCond turns a time filter on the nullable deleted_at into a condition. The
// NotEquals matches the NULL rows too.
func deletedAtCond(f query.TimeFilter) search.Cond {
	if f.NotEquals == nil {
		return search.Time(schema.SystemSessionEnvironDeletedAt, f)
	}
	not := search.NotOrNull(schema.SystemSessionEnvironDeletedAt, search.Time(schema.SystemSessionEnvironDeletedAt, query.TimeFilter{Equals: f.NotEquals}))
	f.NotEquals = nil
	if f == (query.TimeFilter{}) {
		return not
	}
	return search.And(search.Time(schema.SystemSessionEnvironDeletedAt, f), not)
}

func uuidCond(col schema.Col[entity.SystemSessionEnvironID], f query.UUIDFilter) search.Cond {
	return uuidFilterCond(f, func(id uuid.UUID) search.Cond {
		return search.Eq(col, entity.NewID[entity.SystemSessionEnvironKind](id))
	})
}

func rawUUIDCond(col schema.Col[uuid.UUID], f query.UUIDFilter) search.Cond {
	return uuidFilterCond(f, func(id uuid.UUID) search.Cond { return search.Eq(col, id) })
}

// uuidFilterCond turns a UUID filter into a condition, with eq the condition of one id.
func uuidFilterCond(f query.UUIDFilter, eq func(uuid.UUID) search.Cond) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, eq(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(eq(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, search.Or(mapConds(f.In, eq)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(mapConds(f.NotIn, eq)...)))
	}
	return search.And(cs...)
}

func mapConds(ids []uuid.UUID, eq func(uuid.UUID) search.Cond) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = eq(id)
	}
	return out
}

// enumCond turns an enum filter on the string column col into a condition; stored maps a
// value to the string the column holds.
func enumCond[T ~string](col schema.Col[string], f query.EnumFilter[T], stored func(T) string) search.Cond {
	one := func(v T) search.Cond { return search.Eq(col, stored(v)) }
	many := func(vs []T) []search.Cond {
		out := make([]search.Cond, len(vs))
		for i, v := range vs {
			out[i] = one(v)
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, one(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(one(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, search.Or(many(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(many(f.NotIn)...)))
	}
	return search.And(cs...)
}
