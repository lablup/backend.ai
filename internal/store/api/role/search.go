package rolestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/role/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the roles of the whole table (superadmin). A filter with no state
// condition, nested ones included, returns the ready roles only. It reads from the standby
// when the standby replayed the write positions of the request (BEP-1094). A read records no
// audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in role.SearchInput) (query.Result[role.Role], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// ScopedSearch searches the roles of the domains, projects and users in scopes. The caller
// needs the READ of the roles in every scope. A read records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []role.Scope, in role.SearchInput) (query.Result[role.Role], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedRead{s: s, scopes: scopes, in: in})
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s      *Store
	scopes []role.Scope
	in     role.SearchInput
}

func (r scopedRead) Requirement() rbac.Requirement {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return rbac.ScopeRequirement{Op: role.ScopedSearchOperation(), Scopes: ids}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[role.Role], error) {
	lim, err := r.s.presetLimitOf(ctx, tx, r.in.Filter, g.Scopes)
	if err != nil {
		return query.Result[role.Role]{}, err
	}
	q, err := r.s.searchQuery(r.in, lim)
	if err != nil {
		return query.Result[role.Role]{}, err
	}
	return r.s.searcher.Scoped(ctx, tx, g.Scopes, q)
}

func (s *Store) searchQuery(in role.SearchInput, lim *presetLimit) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: s.withDefaultState(in.Filter, lim), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// GlobalCursorSearch reads the roles after a cursor, newest first. The gate is the global READ
// of the roles.
func (s *Store) GlobalCursorSearch(ctx context.Context, in role.CursorInput) (role.CursorPage, error) {
	return pipeline.Read(ctx, s.std.Pipeline, cursorRead{s: s, in: in})
}

// cursorRead is the read of GlobalCursorSearch.
type cursorRead struct {
	s  *Store
	in role.CursorInput
}

func (cursorRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: role.CursorSearchOperation()}
}

func (cursorRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r cursorRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (role.CursorPage, error) {
	q := search.CursorQuery{Where: r.s.withDefaultState(r.in.Filter, nil), Limit: r.in.First, Columns: searchColumns()}
	if r.in.After != nil {
		c, err := r.s.spec.ParseCursor(*r.in.After)
		if err != nil {
			return role.CursorPage{}, err
		}
		q.After = &c
	}
	res, err := r.s.searcher.GlobalCursor(ctx, tx, q)
	if err != nil {
		return role.CursorPage{}, err
	}
	page := role.CursorPage{Items: make([]role.CursorItem, len(res.Cursors)), HasNext: res.HasNext}
	for i, c := range res.Cursors {
		page.Items[i].Cursor = c.String()
		if i < len(res.Items) {
			page.Items[i].Role = res.Items[i]
		}
	}
	return page, nil
}

// GlobalAggregate computes the values of the roles of the whole table, in total and for each
// group (the gate of GlobalSearch). The filter is that of GlobalSearch, so the count of the
// total is the total of a search with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in role.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in role.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: role.AggregateOperation()}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	groups, err := aggregateGroups(r.in.GroupBy)
	if err != nil {
		return query.AggregateResult{}, err
	}
	order, err := aggregateOrder(r.in)
	if err != nil {
		return query.AggregateResult{}, err
	}
	return r.s.spec.Aggregate(ctx, tx, search.AggregateQuery{
		Where: r.s.withDefaultState(r.in.Filter, nil), Groups: groups, Order: order, Limit: r.in.Limit,
	})
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(role.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

func aggregateGroups(in []query.Group[role.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		switch g.Field {
		case role.GroupScopeType:
			out[i] = search.TextGroup(schema.RolesScopeType)
		case role.GroupSource:
			out[i] = search.TextGroup(schema.RolesSource)
		case role.GroupState:
			out[i] = search.TextGroup(schema.RolesState)
		case role.GroupRolePreset:
			out[i] = search.IDGroup(schema.RolesRolePresetID)
		case role.GroupCreatedAt:
			if g.Interval == nil || g.Timezone == nil {
				return nil, invalidSearch("a time group needs an interval and a time zone")
			}
			out[i] = search.TimeGroup(schema.RolesCreatedAt, *g.Interval, *g.Timezone)
		default:
			return nil, invalidSearch("unknown group field")
		}
		if g.Field != role.GroupCreatedAt && (g.Interval != nil || g.Timezone != nil) {
			return nil, invalidSearch("only a time group takes an interval or a time zone")
		}
	}
	return out, nil
}

// aggregateOrder maps the order parts of a request to the order keys of the framework. A key
// part needs its field in the group list.
func aggregateOrder(in role.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		if o.Field == role.PartCount {
			ao.By = query.ByCount
			out[i] = ao
			continue
		}
		field := partGroup(o.Field)
		idx := -1
		for j, g := range in.GroupBy {
			if g.Field == field {
				idx = j
			}
		}
		if idx < 0 {
			return nil, invalidSearch("an order by a group key needs the field in groupBy")
		}
		ao.By, ao.Index = query.ByKey, idx
		out[i] = ao
	}
	return out, nil
}

// partGroup is the group field an order by a group key refers to.
func partGroup(p role.AggregatePart) role.GroupField {
	switch p {
	case role.PartSource:
		return role.GroupSource
	case role.PartState:
		return role.GroupState
	case role.PartRolePreset:
		return role.GroupRolePreset
	case role.PartCreatedAt:
		return role.GroupCreatedAt
	case role.PartScopeType, role.PartCount:
		return role.GroupScopeType
	}
	return role.GroupScopeType
}

// withDefaultState adds the condition state = ready to a filter that names no state.
func (s *Store) withDefaultState(f role.Filter, lim *presetLimit) search.Cond {
	where := filterCond(f, lim)
	if f.HasState() {
		return where
	}
	return search.And(where, search.Eq(schema.RolesState, string(lifecycle.StateReady)))
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f role.Filter, lim *presetLimit) search.Cond {
	var cs []search.Cond
	add := func(c ...search.Cond) { cs = append(cs, c...) }
	add(uuidConds(schema.RolesID, f.EntityID)...)
	if f.Name != nil {
		add(search.Match(schema.RolesName, *f.Name))
	}
	if f.Description != nil {
		add(search.MatchNullable(schema.RolesDescription, *f.Description))
	}
	if f.Source != nil {
		add(enumCond(schema.RolesSource, f.Source))
	}
	if f.State != nil {
		add(enumCond(schema.RolesState, f.State))
	}
	if f.AutoAssign != nil {
		add(search.Eq(schema.RolesAutoAssign, *f.AutoAssign))
	}
	if f.ScopeType != nil {
		add(search.Match(schema.RolesScopeType, *f.ScopeType))
	}
	add(plainUUIDConds(schema.RolesScopeID, f.ScopeID)...)
	add(uuidConds(schema.RolesRolePresetID, f.RolePresetID)...)
	if f.CreatedAt != nil {
		add(search.Time(schema.RolesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		add(search.Time(schema.RolesUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		add(search.Labels(role.Type(), *f.Labels))
	}
	if f.Users != nil {
		add(userRelationCond(*f.Users))
	}
	if f.Permissions != nil {
		add(permissionRelationCond(*f.Permissions))
	}
	if f.RolePreset != nil {
		add(presetRelationCond(*f.RolePreset, lim))
	}
	if f.And != nil {
		add(search.And(filterConds(f.And, lim)...))
	}
	if f.Or != nil {
		add(search.Or(filterConds(f.Or, lim)...))
	}
	if f.Not != nil {
		add(search.Not(search.Or(filterConds(f.Not, lim)...)))
	}
	return search.And(cs...)
}

func filterConds(fs []role.Filter, lim *presetLimit) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f, lim)
	}
	return out
}

// candidatePage is the number of ids one statement reads when the candidate presets are listed;
// a page shorter than it is the last one, so no statement counts the rows.
const candidatePage = 1000

// presetLimit is the role presets a scoped search may relate: the ones the acting user may read.
// A nil *presetLimit relates every preset.
type presetLimit struct{ readable []entity.RolePresetID }

// presetRelationCond is the condition of a role search on the role preset the role was made from.
// Each of some, every and none relates only a ready preset unless its own filter names a state,
// and exists counts the ready presets. A preset the acting user may not read is no preset.
func presetRelationCond(r role.PresetRelation, lim *presetLimit) search.Cond {
	link := search.Link{Child: schema.RolePresetsID, Parent: schema.RolesRolePresetID}
	if lim != nil {
		link.Where = search.In(schema.RolePresetsID, lim.readable)
	}
	ready := func(f role.PresetFilter) search.Cond {
		if f.State != nil {
			return search.Cond{}
		}
		return search.Eq(schema.RolePresetsState, string(lifecycle.StateReady))
	}
	return search.NewRelation(presetCond, link).WithDefault(ready).Cond(query.Relation[role.PresetFilter](r))
}

// usesPreset reports whether the filter, or a filter nested in it, filters by the role preset.
func usesPreset(f role.Filter) bool {
	if f.RolePreset != nil {
		return true
	}
	for _, list := range [][]role.Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if usesPreset(n) {
				return true
			}
		}
	}
	return false
}

// presetLimitOf decides the presets a scoped search relates. The role preset is not owned by the
// role: it is read with READ of the preset, so a filter that uses it sees the presets of the
// roles of the scopes that the acting user may read, and none of the others. A filter that does
// not use it reads nothing, and a user that passes every decision is not limited.
func (s *Store) presetLimitOf(ctx context.Context, tx pgx.Tx, f role.Filter, scopes []entity.RuntimeID) (*presetLimit, error) {
	if !usesPreset(f) {
		return nil, nil
	}
	op := role.ListByPresetOperation()
	gate := s.std.Pipeline.Gate
	all, err := gate.Unrestricted(ctx, op.Operation)
	if err != nil || all {
		return nil, err
	}
	ids := make([]uuid.UUID, len(scopes))
	for i, sc := range scopes {
		ids[i] = sc.UUID
	}
	var candidates []entity.RuntimeID
	for offset := int32(0); ; offset += candidatePage {
		found, err := s.q.ListPresetsOfScopes(ctx, tx, sqlgen.ListPresetsOfScopesParams{ScopeIds: ids, PageLimit: candidatePage, PageOffset: offset})
		if err != nil {
			return nil, db.TranslateError(err, role.Type(), errcode.Search)
		}
		for _, id := range found {
			if id != nil {
				candidates = append(candidates, id.Runtime())
			}
		}
		if len(found) < candidatePage {
			break
		}
	}
	decision, err := gate.Bulk(ctx, tx, op, candidates)
	if err != nil {
		return nil, err
	}
	lim := &presetLimit{readable: make([]entity.RolePresetID, 0, len(decision.Allowed))}
	for _, id := range decision.Allowed {
		v, err := entity.As[entity.RolePresetKind](id)
		if err != nil {
			return nil, err
		}
		lim.readable = append(lim.readable, v)
	}
	return lim, nil
}

// presetCond turns a filter on a role preset into a condition on the columns of role_presets.
func presetCond(f role.PresetFilter) search.Cond {
	var cs []search.Cond
	add := func(c ...search.Cond) { cs = append(cs, c...) }
	add(uuidConds(schema.RolePresetsID, f.EntityID)...)
	if f.Name != nil {
		add(search.Match(schema.RolePresetsName, *f.Name))
	}
	if f.ScopeType != nil {
		add(search.Match(schema.RolePresetsScopeType, *f.ScopeType))
	}
	add(plainUUIDConds(schema.RolePresetsScopeID, f.ScopeID)...)
	if f.AutoAssign != nil {
		add(search.Eq(schema.RolePresetsAutoAssign, *f.AutoAssign))
	}
	if f.AutoAssignToOwner != nil {
		add(search.Eq(schema.RolePresetsAutoAssignToOwner, *f.AutoAssignToOwner))
	}
	if f.State != nil {
		add(enumCond(schema.RolePresetsState, f.State))
	}
	if f.CreatedAt != nil {
		add(search.Time(schema.RolePresetsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		add(search.Time(schema.RolePresetsUpdatedAt, *f.UpdatedAt))
	}
	return search.And(cs...)
}

// permissionRelationCond is the condition of a role search on the permissions of the role.
func permissionRelationCond(r role.PermissionRelation) search.Cond {
	join := schema.PermissionsRoleID
	child := func(f role.PermissionFilter) search.Cond {
		var cs []search.Cond
		cs = append(cs, plainUUIDConds(schema.PermissionsID, f.FieldID)...)
		cs = append(cs, uuidConds(schema.PermissionsRoleID, f.RoleID)...)
		if f.EntityType != nil {
			cs = append(cs, search.Match(schema.PermissionsEntityType, *f.EntityType))
		}
		if f.Permission != nil {
			cs = append(cs, permissionBitCond(f.Permission))
		}
		if f.AllFields != nil {
			cs = append(cs, search.Eq(schema.PermissionsAllFields, *f.AllFields))
		}
		if f.CreatedAt != nil {
			cs = append(cs, search.Time(schema.PermissionsCreatedAt, *f.CreatedAt))
		}
		if len(cs) == 0 {
			return search.Invalid("some, every and none of a relation filter need at least one condition")
		}
		return search.And(cs...)
	}
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, search.Exists(join, child(*r.Some)))
	}
	if r.None != nil {
		cs = append(cs, search.Not(search.Exists(join, child(*r.None))))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(search.Exists(join, search.Not(child(*r.Every)))))
	}
	if r.Exists != nil {
		has := search.Exists(join, search.Cond{})
		if !*r.Exists {
			has = search.Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return search.Invalid("a relation filter needs one of some, every, none and exists")
	}
	return search.And(cs...)
}

// permissionBitCond turns a filter on the permission bit into a condition.
func permissionBitCond(f *query.EnumFilter[int]) search.Cond {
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
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

// enumCond turns an enum filter on col into a condition.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T]) search.Cond {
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
		cs = append(cs, search.Not(search.Eq(col, string(*f.NotEquals))))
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

// uuidConds turns a UUID filter on the typed id column col into conditions. A nil filter has none.
func uuidConds[K entity.Kind](col schema.Col[entity.ID[K]], f *query.UUIDFilter) []search.Cond {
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
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.NotOrNull(col, search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.In(col, ids(f.In)))
	}
	if f.NotIn != nil {
		cs = append(cs, search.NotOrNull(col, search.In(col, ids(f.NotIn))))
	}
	return cs
}

// plainUUIDConds turns a UUID filter on a uuid column that has no typed id into conditions.
func plainUUIDConds(col schema.Col[uuid.UUID], f *query.UUIDFilter) []search.Cond {
	if f == nil {
		return nil
	}
	eqs := func(vs []uuid.UUID) []search.Cond {
		out := make([]search.Cond, len(vs))
		for i, v := range vs {
			out[i] = search.Eq(col, v)
		}
		return out
	}
	var cs []search.Cond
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
