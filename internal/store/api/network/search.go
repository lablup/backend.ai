package networkstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the networks of the whole table (a superadmin or a monitor). A filter
// with no state condition, nested ones included, returns the ready networks only. It reads
// from the standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in network.SearchInput) (query.Result[network.Network], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// ScopedSearch searches the networks of domains and projects. The caller needs the READ of
// networks in every scope, and one refused scope refuses the whole request. A filter with no
// state condition returns the ready networks only. A read records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []network.Scope, in network.SearchInput) (query.Result[network.Network], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedRead{s: s, scopes: scopes, in: in})
}

// ListUnder reads the networks of one scope, the list field under a parent. The gate is the one
// of ScopedSearch, but a parent the acting user may not read has an empty page, not an error.
// A read records no audit entry.
func (s *Store) ListUnder(ctx context.Context, scope network.Scope, in network.SearchInput) (query.Result[network.Network], error) {
	return pipeline.ReadUnder(ctx, s.std.Pipeline, pipeline.Under{Op: network.ScopedSearchOperation(), Parents: []entity.RuntimeID{scope.Runtime()}}, scopedRead{s: s, scopes: []network.Scope{scope}, in: in})
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s      *Store
	scopes []network.Scope
	in     network.SearchInput
}

func (r scopedRead) Requirement() rbac.Requirement {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return rbac.ScopeRequirement{Op: network.ScopedSearchOperation(), Scopes: ids}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[network.Network], error) {
	if len(r.scopes) == 0 {
		return query.Result[network.Network]{}, errcode.NewEntity(network.Type(), errcode.Search, errcode.InvalidInput).
			WithMsg("name at least one domain or project")
	}
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[network.Network]{}, err
	}
	projects, err := r.s.projectScopes(ctx, tx, r.scopes)
	if err != nil {
		return query.Result[network.Network]{}, err
	}
	if len(projects) == 0 {
		return query.Result[network.Network]{Items: []network.Network{}}, nil
	}
	res, err := r.s.searcher.Scoped(ctx, tx, projects, q)
	if err != nil {
		return res, err
	}
	return res, r.s.fill(ctx, tx, res.Items)
}

// projectScopes turns the scopes into the project scopes the Spec has a column for: a domain is
// the projects of the domain.
func (s *Store) projectScopes(ctx context.Context, tx pgx.Tx, scopes []network.Scope) ([]entity.RuntimeID, error) {
	out := make([]entity.RuntimeID, 0, len(scopes))
	var domains []uuid.UUID
	for _, sc := range scopes {
		if sc.Kind == network.ScopeDomain {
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
		return nil, db.TranslateError(err, network.Type(), errcode.Search)
	}
	for _, p := range projects {
		out = append(out, p.Runtime())
	}
	return out, nil
}

// searchQuery turns the input into a query of the search frame.
func (s *Store) searchQuery(in network.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: withDefaultState(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// withDefaultState adds the condition state = ready to a filter that names no state.
func withDefaultState(f network.Filter) search.Cond {
	where := filterCond(f)
	if f.HasState() {
		return where
	}
	return search.And(where, search.Eq(schema.NetworksState, string(network.StateReady)))
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f network.Filter) search.Cond {
	var cs []search.Cond
	cs = append(cs, uuidConds(schema.NetworksID, f.EntityID)...)
	if f.Name != nil {
		cs = append(cs, search.Match(schema.NetworksName, *f.Name))
	}
	if f.Driver != nil {
		cs = append(cs, search.Match(schema.NetworksDriver, *f.Driver))
	}
	cs = append(cs, uuidConds(schema.NetworksProjectID, f.ProjectID)...)
	if f.State != nil {
		cs = append(cs, enumCond(schema.NetworksState, f.State))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.NetworksCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.NetworksUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(network.Type(), *f.Labels))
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

func filterConds(fs []network.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// enumCond turns an enum filter on the string column col into a condition. A filter with no
// operator is rejected, as an empty string filter is.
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
		return search.Or()
	}
	return search.And(cs...)
}

// uuidConds turns a UUID filter on the id column col into conditions. A nil filter has none.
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
		cs = append(cs, search.Not(search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.In(col, ids(f.In)))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.In(col, ids(f.NotIn))))
	}
	return cs
}
