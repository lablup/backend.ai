package sessiontemplatestore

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
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the templates of the whole table (superadmin). It returns the ready
// templates unless the filter has a condition on the state. It reads from the standby when the
// standby replayed the write positions of the request (BEP-1094). A read records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in sessiontemplate.SearchInput) (query.Result[sessiontemplate.SessionTemplate], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// withDefaultState is the condition of the filter, with the ready state when the filter
// names none.
func withDefaultState(f sessiontemplate.Filter) search.Cond {
	where := filterCond(f)
	if hasState(f) {
		return where
	}
	return search.And(where, search.Eq(schema.SessionTemplatesState, string(lifecycle.StateReady)))
}

// hasState reports whether the filter, or a filter it nests, has a condition on the state.
func hasState(f sessiontemplate.Filter) bool {
	if f.State != nil {
		return true
	}
	for _, list := range [][]sessiontemplate.Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if hasState(n) {
				return true
			}
		}
	}
	return false
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f sessiontemplate.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.SessionTemplatesID, *f.EntityID, false))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.SessionTemplatesName, *f.Name))
	}
	if f.SessionType != nil {
		cs = append(cs, search.Match(schema.SessionTemplatesSessionType, *f.SessionType))
	}
	if f.ProjectID != nil {
		cs = append(cs, uuidCond(schema.SessionTemplatesProjectID, *f.ProjectID, true))
	}
	if f.UserID != nil {
		cs = append(cs, uuidCond(schema.SessionTemplatesUserID, *f.UserID, false))
	}
	if f.State != nil {
		cs = append(cs, stateCond(*f.State))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.SessionTemplatesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.SessionTemplatesUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(sessiontemplate.Type(), *f.Labels))
	}
	if f.KernelGroups != nil {
		cs = append(cs, kernelGroupRelation().Cond(*f.KernelGroups))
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

// kernelGroupRelation registers the kernel groups of a template: the child rows whose template
// id equals the id of the template.
func kernelGroupRelation() search.Relation[sessiontemplate.KernelGroupFilter] {
	return search.NewRelation(kernelGroupCond, search.Link{Child: schema.SessionTemplateKernelGroupsSessionTemplateID, Parent: schema.SessionTemplatesID})
}

// kernelGroupCond turns a filter on a kernel group into a condition.
func kernelGroupCond(f sessiontemplate.KernelGroupFilter) search.Cond {
	var cs []search.Cond
	if f.FieldID != nil {
		cs = append(cs, rawUUIDCond(schema.SessionTemplateKernelGroupsID, *f.FieldID))
	}
	if f.Role != nil {
		cs = append(cs, search.Match(schema.SessionTemplateKernelGroupsRole, *f.Role))
	}
	return search.And(cs...)
}

// rawUUIDCond turns a UUID filter on a plain uuid column that is never NULL into a condition.
func rawUUIDCond(col schema.Col[uuid.UUID], f query.UUIDFilter) search.Cond {
	anyOf := func(ids []uuid.UUID) search.Cond {
		out := make([]search.Cond, len(ids))
		for i, id := range ids {
			out[i] = search.Eq(col, id)
		}
		return search.Or(out...)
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
	return search.And(cs...)
}

func filterConds(fs []sessiontemplate.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

func stateCond(f query.EnumFilter[lifecycle.State]) search.Cond {
	var cs []search.Cond
	col := schema.SessionTemplatesState
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, string(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(stateConds(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(stateConds(f.NotIn)...)))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

func stateConds(vs []lifecycle.State) []search.Cond {
	out := make([]search.Cond, len(vs))
	for i, v := range vs {
		out[i] = search.Eq(schema.SessionTemplatesState, string(v))
	}
	return out
}

// uuidCond turns a UUID filter on the id column col into a condition. The not operators of a
// column that may be NULL match its NULL rows too.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter, nullable bool) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, entity.NewID[K](*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, negate(col, search.Eq(col, entity.NewID[K](*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, negate(col, search.Or(uuidConds(col, f.NotIn)...), nullable))
	}
	return search.And(cs...)
}

func uuidConds[K entity.Kind](col schema.Col[entity.ID[K]], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, entity.NewID[K](id))
	}
	return out
}

// ScopedSearch searches the templates of the domains, projects and users in scopes. The caller
// needs the READ of the templates in every scope. It returns the ready templates unless the
// filter has a condition on the state. A read records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []sessiontemplate.Scope, in sessiontemplate.SearchInput) (query.Result[sessiontemplate.SessionTemplate], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedRead{s: s, scopes: scopes, in: in})
}

// MySearch searches the templates of the acting user.
func (s *Store) MySearch(ctx context.Context, in sessiontemplate.SearchInput) (query.Result[sessiontemplate.SessionTemplate], error) {
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return query.Result[sessiontemplate.SessionTemplate]{}, errcode.NewEntity(sessiontemplate.Type(), errcode.Search, errcode.Unauthorized)
	}
	return s.ScopedSearch(ctx, []sessiontemplate.Scope{sessiontemplate.UserScope(user.ID)}, in)
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s      *Store
	scopes []sessiontemplate.Scope
	in     sessiontemplate.SearchInput
}

func (r scopedRead) Requirement() rbac.Requirement {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return rbac.ScopeRequirement{Op: sessiontemplate.ScopedSearchOperation(), Scopes: ids}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[sessiontemplate.SessionTemplate], error) {
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[sessiontemplate.SessionTemplate]{}, err
	}
	res, err := r.s.searcher.Scoped(ctx, tx, g.Scopes, q)
	if err != nil {
		return query.Result[sessiontemplate.SessionTemplate]{}, err
	}
	if len(res.Items) > 0 {
		if err := r.s.rows.Fill(ctx, tx, res.Items); err != nil {
			return query.Result[sessiontemplate.SessionTemplate]{}, err
		}
	}
	return res, nil
}

// negate is the not of c on col: a column that may be NULL matches its NULL rows too.
func negate[T any](col schema.Col[T], c search.Cond, nullable bool) search.Cond {
	if nullable {
		return search.NotOrNull(col, c)
	}
	return search.Not(c)
}
