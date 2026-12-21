package vfolderstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/vfolder/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the vfolders of the whole table (a superadmin or a monitor). A filter
// with no state condition, nested ones included, returns the ready vfolders only. It reads from
// the standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in vfolder.SearchInput) (query.Result[vfolder.VFolder], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// ScopedSearch searches the vfolders of the domains, projects and users of the scope. The
// permission is asked of each scope, and one refused scope refuses the whole request. A user
// scope is the personal project of the user. A filter with no state condition returns the ready
// vfolders only.
func (s *Store) ScopedSearch(ctx context.Context, scope vfolder.Scope, in vfolder.SearchInput) (query.Result[vfolder.VFolder], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedSearchRead{s: s, scope: scope, in: in})
}

// ListUnder reads the vfolders of one domain, project or user, the list field under a parent.
// The gate is the one of ScopedSearch, but a parent the acting user may not read has an empty
// page, not an error. A scope that names no parent or several is invalid input.
func (s *Store) ListUnder(ctx context.Context, scope vfolder.Scope, in vfolder.SearchInput) (query.Result[vfolder.VFolder], error) {
	ids := scope.Runtime()
	if len(ids) != 1 {
		return query.Result[vfolder.VFolder]{}, errcode.NewEntity(vfolder.Type(), errcode.Search, errcode.InvalidInput).
			WithMsg("name exactly one domain, project or user")
	}
	return pipeline.ReadUnder(ctx, s.std.Pipeline, vfolder.ScopedSearchOperation(), ids[0], scopedSearchRead{s: s, scope: scope, in: in})
}

type scopedSearchRead struct {
	s     *Store
	scope vfolder.Scope
	in    vfolder.SearchInput
}

func (r scopedSearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: vfolder.ScopedSearchOperation(), Scopes: r.scope.Runtime()}
}

func (scopedSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedSearchRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[vfolder.VFolder], error) {
	if len(g.Scopes) == 0 {
		return query.Result[vfolder.VFolder]{}, errcode.NewEntity(vfolder.Type(), errcode.Search, errcode.InvalidInput).
			WithMsg("name at least one domain, project or user")
	}
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[vfolder.VFolder]{}, err
	}
	projects, err := r.s.q.ProjectsOfScopes(ctx, tx, scopeIDs(r.scope))
	if err != nil {
		return query.Result[vfolder.VFolder]{}, db.TranslateError(err, vfolder.Type(), errcode.Search)
	}
	if len(projects) == 0 {
		return query.Result[vfolder.VFolder]{Items: []vfolder.VFolder{}}, nil
	}
	scopes := make([]entity.RuntimeID, len(projects))
	for i, p := range projects {
		scopes[i] = p.Runtime()
	}
	res, err := r.s.searcher.Scoped(ctx, tx, scopes, q)
	if err != nil {
		return query.Result[vfolder.VFolder]{}, err
	}
	return res, r.s.fill(ctx, tx, res.Items)
}

func scopeIDs(s vfolder.Scope) sqlgen.ProjectsOfScopesParams {
	out := sqlgen.ProjectsOfScopesParams{}
	for _, id := range s.Domains {
		out.DomainIds = append(out.DomainIds, id.UUID())
	}
	for _, id := range s.Projects {
		out.ProjectIds = append(out.ProjectIds, id.UUID())
	}
	for _, id := range s.Users {
		out.UserIds = append(out.UserIds, id.UUID())
	}
	return out
}

// MySearch searches the vfolders of the personal project of the acting user and the vfolders
// shared with the user. A filter with no state condition returns the ready vfolders only.
func (s *Store) MySearch(ctx context.Context, in vfolder.SearchInput) (query.Result[vfolder.VFolder], error) {
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return query.Result[vfolder.VFolder]{}, errcode.NewEntity(vfolder.Type(), errcode.Search, errcode.Unauthorized)
	}
	project, err := s.personalProjectOf(ctx, actor.ID, errcode.Search)
	if err != nil {
		return query.Result[vfolder.VFolder]{}, err
	}
	return pipeline.Read(ctx, s.std.Pipeline, mySearchRead{s: s, actor: actor, project: project, in: in})
}

type mySearchRead struct {
	s       *Store
	actor   requestctx.ActorUser
	project entity.ProjectID
	in      vfolder.SearchInput
}

func (r mySearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: vfolder.ScopedSearchOperation(), Scopes: []entity.RuntimeID{r.project.Runtime()}}
}

func (mySearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r mySearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[vfolder.VFolder], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[vfolder.VFolder]{}, err
	}
	shared, err := r.s.q.SharedVFolders(ctx, tx, sqlgen.SharedVFoldersParams{ReadBit: int32(rbac.PermissionRead), UserID: uuid.NullUUID{UUID: r.actor.ID.UUID(), Valid: true}})
	if err != nil {
		return query.Result[vfolder.VFolder]{}, db.TranslateError(err, vfolder.Type(), errcode.Search)
	}
	ids := make([]entity.VFolderID, len(shared))
	for i, id := range shared {
		ids[i] = entity.NewID[entity.VFolderKind](id)
	}
	mine := search.Eq(schema.VfoldersProjectID, r.project)
	if len(ids) > 0 {
		mine = search.Or(mine, search.In(schema.VfoldersID, ids))
	}
	q.Where = search.And(q.Where, mine)
	res, err := r.s.searcher.Global(ctx, tx, q)
	if err != nil {
		return query.Result[vfolder.VFolder]{}, err
	}
	return res, r.s.fill(ctx, tx, res.Items)
}

// searchQuery turns the input into a query of the search frame.
func (s *Store) searchQuery(in vfolder.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: s.withDefaultState(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// withDefaultState adds the condition state = ready to a filter that names no state.
func (s *Store) withDefaultState(f vfolder.Filter) search.Cond {
	where := s.filterCond(f)
	if f.HasState() {
		return where
	}
	return search.And(where, search.Eq(schema.VfoldersState, string(lifecycle.StateReady)))
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func (s *Store) filterCond(f vfolder.Filter) search.Cond {
	var cs []search.Cond
	if f.Name != nil {
		cs = append(cs, search.Match(schema.VfoldersName, *f.Name))
	}
	cs = append(cs, uuidConds(schema.VfoldersID, f.EntityID, false)...)
	cs = append(cs, uuidConds(schema.VfoldersProjectID, f.ProjectID, false)...)
	cs = append(cs, uuidConds(schema.VfoldersCreatorID, f.CreatorID, true)...)
	cs = append(cs, uuidConds(schema.VfoldersStorageVolumeID, f.StorageVolumeID, true)...)
	if f.UsageMode != nil {
		cs = append(cs, enumCond(schema.VfoldersUsageMode, f.UsageMode, false))
	}
	if f.Cloneable != nil {
		cs = append(cs, search.Eq(schema.VfoldersCloneable, *f.Cloneable))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.VfoldersState, f.State, false))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.VfoldersDesiredState, f.DesiredState, true))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.VfoldersCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.VfoldersUpdatedAt, *f.UpdatedAt))
	}
	if f.DeletedAt != nil {
		cs = append(cs, search.Time(schema.VfoldersDeletedAt, *f.DeletedAt))
	}
	if f.AutoMounts != nil {
		cs = append(cs, autoMountRelationCond(*f.AutoMounts))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(vfolder.Type(), *f.Labels))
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

func (s *Store) filterConds(fs []vfolder.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = s.filterCond(f)
	}
	return out
}

// autoMountRelationCond turns the condition of a vfolder search on the auto mounts of the
// vfolder into a condition on the vfolder: some is an Exists, none its negation, every the
// negation of an Exists of the auto mounts that do not match, so a vfolder with no auto mount
// satisfies it, and exists tells whether there is an auto mount at all. A matching mode with no
// condition, and a filter that sets no mode, are invalid.
func autoMountRelationCond(r vfolder.AutoMountRelationFilter) search.Cond {
	join := schema.VfolderAutoMountsVfolderID
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, search.Exists(join, autoMountChildCond(*r.Some)))
	}
	if r.None != nil {
		cs = append(cs, search.Not(search.Exists(join, autoMountChildCond(*r.None))))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(search.Exists(join, search.Not(autoMountChildCond(*r.Every)))))
	}
	if r.Exists != nil {
		has := search.Exists(join, search.And())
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

// autoMountChildCond is the condition of a matching mode on the auto mounts. A mode with no
// condition is invalid.
func autoMountChildCond(f vfolder.AutoMountFilter) search.Cond {
	if f.IsEmpty() {
		return search.Invalid("some, every and none of a relation filter need at least one condition")
	}
	var cs []search.Cond
	if f.MountDestination != nil {
		cs = append(cs, search.Match(schema.VfolderAutoMountsMountDestination, *f.MountDestination))
	}
	cs = append(cs, uuidConds(schema.VfolderAutoMountsID, f.EntityID, false)...)
	cs = append(cs, uuidConds(schema.VfolderAutoMountsVfolderID, f.VFolderID, false)...)
	cs = append(cs, uuidConds(schema.VfolderAutoMountsProjectID, f.ProjectID, true)...)
	cs = append(cs, uuidConds(schema.VfolderAutoMountsUserID, f.UserID, true)...)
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
	return search.And(cs...)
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
