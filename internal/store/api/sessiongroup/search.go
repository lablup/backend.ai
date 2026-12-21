package sessiongroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the session groups of the whole table, the groups a replica group
// owns included (a superadmin). It reads from the standby when the standby replayed the
// write positions of the request (BEP-1094). A read records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in sessiongroup.SearchInput) (query.Result[sessiongroup.SessionGroup], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// ScopedSearch searches the session groups of domains, projects and users, leaving out the
// groups a replica group owns. The caller needs the READ of session groups in every scope. A
// read records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []sessiongroup.Scope, in sessiongroup.SearchInput) (query.Result[sessiongroup.SessionGroup], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedRead{s: s, scopes: scopes, in: in})
}

// ListUnder reads the session groups of one scope, the list field under a parent. The gate is the one
// of ScopedSearch, but a parent the acting user may not read has an empty page, not an error.
// A read records no audit entry.
func (s *Store) ListUnder(ctx context.Context, scope sessiongroup.Scope, in sessiongroup.SearchInput) (query.Result[sessiongroup.SessionGroup], error) {
	return pipeline.ReadUnder(ctx, s.std.Pipeline, pipeline.Under{Op: sessiongroup.ScopedSearchOperation(), Parents: []entity.RuntimeID{scope.Runtime()}}, scopedRead{s: s, scopes: []sessiongroup.Scope{scope}, in: in})
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s      *Store
	scopes []sessiongroup.Scope
	in     sessiongroup.SearchInput
}

func (r scopedRead) Requirement() rbac.Requirement {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return rbac.ScopeRequirement{Op: sessiongroup.ScopedSearchOperation(), Scopes: ids}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[sessiongroup.SessionGroup], error) {
	scopes, err := r.s.columnScopes(ctx, tx, r.scopes)
	if err != nil {
		return query.Result[sessiongroup.SessionGroup]{}, err
	}
	if len(scopes) == 0 {
		return query.Result[sessiongroup.SessionGroup]{Items: []sessiongroup.SessionGroup{}}, nil
	}
	var rd readable
	if hasSessions(r.in.Filter) {
		if rd, err = r.s.readableSessions(ctx, tx, scopes); err != nil {
			return query.Result[sessiongroup.SessionGroup]{}, err
		}
	}
	q, err := r.s.searchQueryFor(r.in, rd)
	if err != nil {
		return query.Result[sessiongroup.SessionGroup]{}, err
	}
	q.Where = search.And(q.Where, search.Not(search.Exists(schema.ReplicaGroupsSessionGroupID, search.Cond{})))
	res, err := r.s.searcher.Scoped(ctx, tx, scopes, q)
	if err != nil {
		return res, err
	}
	return res, r.s.fill(ctx, tx, res.Items)
}

// columnScopes turns the scopes into the project and user scopes the Spec has a column for:
// a domain is the projects of the domain.
func (s *Store) columnScopes(ctx context.Context, tx pgx.Tx, scopes []sessiongroup.Scope) ([]entity.RuntimeID, error) {
	out := make([]entity.RuntimeID, 0, len(scopes))
	var domains []uuid.UUID
	for _, sc := range scopes {
		if sc.Kind == sessiongroup.ScopeDomain {
			domains = append(domains, sc.ID.UUID)
			continue
		}
		out = append(out, sc.ID)
	}
	if len(domains) == 0 {
		return out, nil
	}
	projects, err := s.q.ProjectsOfDomains(ctx, tx, domains)
	if err != nil {
		return nil, db.TranslateError(err, sessiongroup.Type(), errcode.Search)
	}
	for _, p := range projects {
		out = append(out, p.Runtime())
	}
	return out, nil
}

func (s *Store) searchQuery(in sessiongroup.SearchInput) (search.Query, error) {
	return s.searchQueryFor(in, readable{})
}

// searchQueryFor is searchQuery with the sessions that the relations of the filter may read.
func (s *Store) searchQueryFor(in sessiongroup.SearchInput, r readable) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCondOf(in.Filter, r), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f sessiongroup.Filter) search.Cond { return filterCondOf(f, readable{}) }

// filterCondOf is filterCond with the sessions that the relations of the filter may read.
func filterCondOf(f sessiongroup.Filter, r readable) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.SessionGroupsID, *f.EntityID))
	}
	if f.ProjectID != nil {
		cs = append(cs, uuidCond(schema.SessionGroupsProjectID, *f.ProjectID))
	}
	if f.OwnerUserID != nil {
		cs = append(cs, uuidCond(schema.SessionGroupsOwnerUserID, *f.OwnerUserID))
	}
	if f.Direction != nil {
		cs = append(cs, enumCond(schema.SessionGroupsPlacementDirection, *f.Direction))
	}
	if f.Enforcement != nil {
		cs = append(cs, enumCond(schema.SessionGroupsPlacementEnforcement, *f.Enforcement))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.SessionGroupsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.SessionGroupsUpdatedAt, *f.UpdatedAt))
	}
	if f.DeletedAt != nil {
		cs = append(cs, deletedAtCond(*f.DeletedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(sessiongroup.Type(), *f.Labels))
	}
	if f.Sessions != nil {
		cs = append(cs, sessionRelation(r).Cond(*f.Sessions))
	}
	if f.And != nil {
		cs = append(cs, search.And(filterConds(f.And, r)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(filterConds(f.Or, r)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(filterConds(f.Not, r)...)))
	}
	return search.And(cs...)
}

func filterConds(fs []sessiongroup.Filter, r readable) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCondOf(f, r)
	}
	return out
}

// deletedAtCond turns a time filter on the nullable deleted_at into a condition. The
// NotEquals matches the NULL rows too.
func deletedAtCond(f query.TimeFilter) search.Cond {
	if f.NotEquals == nil {
		return search.Time(schema.SessionGroupsDeletedAt, f)
	}
	not := search.NotOrNull(schema.SessionGroupsDeletedAt, search.Time(schema.SessionGroupsDeletedAt, query.TimeFilter{Equals: f.NotEquals}))
	f.NotEquals = nil
	if f == (query.TimeFilter{}) {
		return not
	}
	return search.And(search.Time(schema.SessionGroupsDeletedAt, f), not)
}

// uuidCond turns a UUID filter on the typed id column col into a condition.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, entity.NewID[K](*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, entity.NewID[K](*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(uuidConds(col, f.NotIn)...)))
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

// enumCond turns an enum filter on the string column col into a condition.
func enumCond[T ~string](col schema.Col[string], f query.EnumFilter[T]) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, string(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, anyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(col, f.NotIn)))
	}
	return search.And(cs...)
}

func anyOf[T ~string](col schema.Col[string], vs []T) search.Cond {
	cs := make([]search.Cond, len(vs))
	for i, v := range vs {
		cs[i] = search.Eq(col, string(v))
	}
	return search.Or(cs...)
}
