package permissionstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the permissions of every role (superadmin). A read records no audit
// entry.
func (s *Store) GlobalSearch(ctx context.Context, in permission.SearchInput) (query.Result[permission.Permission], error) {
	return pipeline.Read(ctx, s.env, searchRead{s: s, in: in})
}

// ScopedSearch searches the permissions of the roles in scopes. The caller needs READ of every
// role; a caller that may read the permissions as a whole needs no role.
func (s *Store) ScopedSearch(ctx context.Context, scopes []permission.Scope, in permission.SearchInput) (query.Result[permission.Permission], error) {
	return pipeline.Read(ctx, s.env, searchRead{s: s, in: in, scopes: scopes, scoped: true})
}

// searchRead is the read of GlobalSearch and ScopedSearch.
type searchRead struct {
	s      *Store
	in     permission.SearchInput
	scopes []permission.Scope
	scoped bool
}

func (r searchRead) Requirement() rbac.Requirement {
	if !r.scoped {
		return rbac.GlobalRequirement{Op: permission.SearchOperation()}
	}
	owners := make([]rbac.SingleRequirement, len(r.scopes))
	for i, sc := range r.scopes {
		owners[i] = rbac.SingleRequirement{Op: permission.ReadOperation(), ID: sc.ID}
	}
	return rbac.FieldRequirement{Owners: owners, Global: permission.SearchOperation()}
}

func (searchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r searchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[permission.Permission], error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, r.in.Order)
	if err != nil {
		return query.Result[permission.Permission]{}, err
	}
	q := search.Query{Where: filterCond(r.in.Filter), Order: order, Page: r.in.Page, Columns: columns(), Skip: r.in.Skip}
	var res query.Result[permission.Permission]
	if r.scoped {
		ids := make([]entity.RuntimeID, len(r.scopes))
		for i, sc := range r.scopes {
			ids[i] = sc.ID
		}
		res, err = r.s.searcher.Scoped(ctx, tx, ids, q)
	} else {
		res, err = r.s.searcher.Global(ctx, tx, q)
	}
	if err != nil {
		return res, err
	}
	return res, r.s.attachFields(ctx, tx, res.Items)
}

func filterCond(f permission.Filter) search.Cond {
	var cs []search.Cond
	if f.FieldID != nil {
		cs = append(cs, uuidConds(schema.PermissionsID, f.FieldID)...)
	}
	if f.RoleID != nil {
		cs = append(cs, roleConds(f.RoleID)...)
	}
	if f.EntityType != nil {
		cs = append(cs, search.Match(schema.PermissionsEntityType, *f.EntityType))
	}
	if f.Bit != nil {
		cs = append(cs, bitCond(f.Bit))
	}
	if f.AllFields != nil {
		cs = append(cs, search.Eq(schema.PermissionsAllFields, *f.AllFields))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.PermissionsCreatedAt, *f.CreatedAt))
	}
	for _, e := range []struct {
		list []permission.Filter
		wrap func(...search.Cond) search.Cond
	}{
		{f.And, search.And},
		{f.Or, search.Or},
		{f.Not, func(c ...search.Cond) search.Cond { return search.Not(search.Or(c...)) }},
	} {
		if e.list == nil {
			continue
		}
		sub := make([]search.Cond, len(e.list))
		for i, n := range e.list {
			sub[i] = filterCond(n)
		}
		cs = append(cs, e.wrap(sub...))
	}
	return search.And(cs...)
}

func uuidConds(col schema.Col[uuid.UUID], f *query.UUIDFilter) []search.Cond {
	var cs []search.Cond
	eqs := func(vs []uuid.UUID) []search.Cond {
		out := make([]search.Cond, len(vs))
		for i, v := range vs {
			out[i] = search.Eq(col, v)
		}
		return out
	}
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, *f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.NotOrNull(col, search.Eq(col, *f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, search.Or(eqs(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.NotOrNull(col, search.Or(eqs(f.NotIn)...)))
	}
	return cs
}

func roleConds(f *query.UUIDFilter) []search.Cond {
	id := entity.NewID[entity.RoleKind]
	ids := func(vs []uuid.UUID) []entity.RoleID {
		out := make([]entity.RoleID, len(vs))
		for i, v := range vs {
			out[i] = id(v)
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(schema.PermissionsRoleID, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.NotOrNull(schema.PermissionsRoleID, search.Eq(schema.PermissionsRoleID, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.In(schema.PermissionsRoleID, ids(f.In)))
	}
	if f.NotIn != nil {
		cs = append(cs, search.NotOrNull(schema.PermissionsRoleID, search.In(schema.PermissionsRoleID, ids(f.NotIn))))
	}
	return cs
}

func bitCond(f *query.EnumFilter[int]) search.Cond {
	bit := func(v int) search.Cond { return search.Eq(schema.PermissionsPermission, int16(v)) }
	anyOf := func(vs []int) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = bit(v)
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, bit(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(bit(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(f.NotIn)))
	}
	return search.And(cs...)
}
