package vfolderautomountstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/vfolderautomount"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the auto mounts of the whole table (a superadmin or a monitor). A
// filter with no state condition, nested ones included, returns the ready auto mounts only.
// It reads from the standby when the standby replayed the write positions of the request
// (BEP-1094) and records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in vfolderautomount.SearchInput) (query.Result[vfolderautomount.AutoMount], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// ScopedSearch searches the auto mounts of the projects, users and vfolders of the scope. The
// permission is asked of each scope, and one refused scope refuses the whole request. A user
// scope is the auto mounts held by the user: the auto mounts of the personal project are held
// by the project. A filter with no state condition returns the ready auto mounts only. It reads
// from the standby when the standby replayed the write positions of the request and records
// no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scope vfolderautomount.Scope, in vfolderautomount.SearchInput) (query.Result[vfolderautomount.AutoMount], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedSearchRead{s: s, scope: scope, in: in})
}

type scopedSearchRead struct {
	s     *Store
	scope vfolderautomount.Scope
	in    vfolderautomount.SearchInput
}

func (r scopedSearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: vfolderautomount.ScopedSearchOperation(), Scopes: r.scope.Runtime()}
}

func (scopedSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedSearchRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[vfolderautomount.AutoMount], error) {
	if len(g.Scopes) == 0 {
		return query.Result[vfolderautomount.AutoMount]{}, errcode.NewEntity(vfolderautomount.Type(), errcode.Search, errcode.InvalidInput).
			WithMsg("name at least one project, user or vfolder")
	}
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[vfolderautomount.AutoMount]{}, err
	}
	return r.s.searcher.Scoped(ctx, tx, g.Scopes, q)
}

// ListUnder reads the auto mounts of one project, user or vfolder, the list field under that
// parent. The gate is the one of ScopedSearch, but a parent the acting user may not read has
// an empty page, not an error. A scope that names no parent or several is invalid input. It
// reads from the standby when the standby replayed the write positions of the request and
// records no audit entry.
func (s *Store) ListUnder(ctx context.Context, scope vfolderautomount.Scope, in vfolderautomount.SearchInput) (query.Result[vfolderautomount.AutoMount], error) {
	ids := scope.Runtime()
	if len(ids) != 1 {
		return query.Result[vfolderautomount.AutoMount]{}, errcode.NewEntity(vfolderautomount.Type(), errcode.Search, errcode.InvalidInput).
			WithMsg("name exactly one project, user or vfolder")
	}
	return pipeline.ReadUnder(ctx, s.std.Pipeline, vfolderautomount.ScopedSearchOperation(), ids[0], scopedSearchRead{s: s, scope: scope, in: in})
}

// searchQuery turns the input into a query of the search frame.
func (s *Store) searchQuery(in vfolderautomount.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: s.withDefaultState(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// withDefaultState adds the condition state = ready to a filter that names no state.
func (s *Store) withDefaultState(f vfolderautomount.Filter) search.Cond {
	where := s.filterCond(f)
	if f.HasState() {
		return where
	}
	return search.And(where, search.Eq(schema.VfolderAutoMountsState, string(lifecycle.StateReady)))
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func (s *Store) filterCond(f vfolderautomount.Filter) search.Cond {
	var cs []search.Cond
	if f.MountDestination != nil {
		cs = append(cs, search.Match(schema.VfolderAutoMountsMountDestination, *f.MountDestination))
	}
	cs = append(cs, uuidConds(schema.VfolderAutoMountsID, f.EntityID, false)...)
	cs = append(cs, uuidConds(schema.VfolderAutoMountsProjectID, f.ProjectID, true)...)
	cs = append(cs, uuidConds(schema.VfolderAutoMountsUserID, f.UserID, true)...)
	cs = append(cs, uuidConds(schema.VfolderAutoMountsVfolderID, f.VFolderID, false)...)
	if f.MountPermission != nil {
		cs = append(cs, enumCond(schema.VfolderAutoMountsMountPermission, f.MountPermission, false))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.VfolderAutoMountsState, f.State, false))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.VfolderAutoMountsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.VfolderAutoMountsUpdatedAt, *f.UpdatedAt))
	}
	if f.DeletedAt != nil {
		cs = append(cs, search.Time(schema.VfolderAutoMountsDeletedAt, *f.DeletedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(vfolderautomount.Type(), *f.Labels))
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

func (s *Store) filterConds(fs []vfolderautomount.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = s.filterCond(f)
	}
	return out
}

// enumCond turns an enum filter on col into a condition. A column that may be NULL matches a
// not condition on its NULL rows too, as NULL is not any value.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
	not := func(c search.Cond) search.Cond {
		if nullable {
			return search.NotOrNull(col, c)
		}
		return search.Not(c)
	}
	anyOf := func(vs []T) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = search.Eq(col, string(v))
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, not(search.Eq(col, string(*f.NotEquals))))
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

// uuidConds turns a UUID filter on the id column col into conditions. A nil filter has none. A
// column that may be NULL matches the not operators on its NULL rows too.
func uuidConds[K entity.Kind](col schema.Col[entity.ID[K]], f *query.UUIDFilter, nullable bool) []search.Cond {
	if f == nil {
		return nil
	}
	id := entity.NewID[K]
	ids := func(vs []uuid.UUID) []entity.ID[K] {
		out := make([]entity.ID[K], len(vs))
		for i, v := range vs {
			out[i] = id(v)
		}
		return out
	}
	not := func(c search.Cond) search.Cond {
		if nullable {
			return search.NotOrNull(col, c)
		}
		return search.Not(c)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, not(search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.In(col, ids(f.In)))
	}
	if f.NotIn != nil {
		cs = append(cs, not(search.In(col, ids(f.NotIn))))
	}
	return cs
}
