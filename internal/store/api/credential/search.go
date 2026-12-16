package credentialstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/credential/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ScopedSearch searches the credentials the scopes own: the domains, projects and users named.
// The caller needs the READ of the credentials in every scope. A filter with no state
// condition, nested ones included, returns the ready credentials only. It reads from the
// standby when the standby replayed the write positions of the request and records no audit
// entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []credential.Scope, in credential.SearchInput) (query.Result[credential.Credential], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedRead{s: s, scopes: scopes, in: in})
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s      *Store
	scopes []credential.Scope
	in     credential.SearchInput
}

func (r scopedRead) Requirement() rbac.Requirement {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return rbac.ScopeRequirement{Op: credential.ScopedSearchOperation(), Scopes: ids}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[credential.Credential], error) {
	var zero query.Result[credential.Credential]
	q, err := r.s.searchQuery(ctx, tx, r.in)
	if err != nil {
		return zero, err
	}
	types := make([]string, len(g.Scopes))
	ids := make([]uuid.UUID, len(g.Scopes))
	for i, sc := range g.Scopes {
		types[i], ids[i] = string(sc.Type), sc.UUID
	}
	owned, err := r.s.q.ListCredentialIDsOfScopes(ctx, tx, sqlgen.ListCredentialIDsOfScopesParams{ScopeTypes: types, ScopeIds: ids})
	if err != nil {
		return zero, db.TranslateError(err, credential.Type(), errcode.Search)
	}
	if len(owned) == 0 {
		return query.Result[credential.Credential]{Items: []credential.Credential{}}, nil
	}
	list := make([]entity.CredentialID, len(owned))
	for i, id := range owned {
		list[i] = entity.NewID[entity.CredentialKind](id)
	}
	q.Where = search.And(q.Where, search.In(schema.CredentialsID, list))
	res, err := r.s.searcher.Global(ctx, tx, q)
	if err != nil {
		return zero, err
	}
	return r.s.fill(ctx, tx, res)
}

// searchQuery is the query of the input: the order, the default state and the page.
func (s *Store) searchQuery(ctx context.Context, tx pgx.Tx, in credential.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	ids := resolvedNamespaces{}
	if err := s.resolveNamespaces(ctx, tx, in.Filter, ids); err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: withDefaultState(in.Filter, ids), Order: order, Page: in.Page, Columns: credentialColumns(), Skip: in.Skip}, nil
}

// fill names the secret fields and sets the server of each credential of a page.
func (s *Store) fill(ctx context.Context, tx pgx.Tx, res query.Result[storedRow]) (query.Result[credential.Credential], error) {
	out := query.Result[credential.Credential]{Total: res.Total, Items: make([]credential.Credential, 0, len(res.Items))}
	if len(res.Items) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(res.Items))
	for i, it := range res.Items {
		ids[i] = it.credential.ID.UUID()
	}
	links, err := s.q.ListCredentialRegistries(ctx, tx, ids)
	if err != nil {
		return out, db.TranslateError(err, credential.Type(), errcode.Search)
	}
	registries := make(map[entity.CredentialID]entity.ContainerRegistryID, len(links))
	for _, l := range links {
		registries[l.CredentialID] = l.RegistryID
	}
	for _, it := range res.Items {
		v := it.credential
		if v.SecretFields, err = s.secretFields(ctx, v.Type, it.secret); err != nil {
			return out, err
		}
		if reg, ok := registries[v.ID]; ok {
			v.RegistryID = &reg
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}

// withDefaultState adds the condition state = ready to a filter that names no state.
func withDefaultState(f credential.Filter, ids resolvedNamespaces) search.Cond {
	where := filterCond(f, ids)
	if f.HasState() {
		return where
	}
	return search.And(where, search.Eq(schema.CredentialsState, string(lifecycle.StateReady)))
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f credential.Filter, ids resolvedNamespaces) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.CredentialsID, *f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.CredentialsName, *f.Name))
	}
	if f.Type != nil {
		cs = append(cs, search.Match(schema.CredentialsType, *f.Type))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.CredentialsState, f.State, false))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.CredentialsDesiredState, f.DesiredState, true))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.CredentialsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.CredentialsUpdatedAt, *f.UpdatedAt))
	}
	if f.Namespaces != nil {
		cs = append(cs, namespaceRelationCond(*f.Namespaces, ids))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(credential.Type(), *f.Labels))
	}
	if f.And != nil {
		cs = append(cs, search.And(filterConds(f.And, ids)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(filterConds(f.Or, ids)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(filterConds(f.Not, ids)...)))
	}
	return search.And(cs...)
}

func filterConds(fs []credential.Filter, ids resolvedNamespaces) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f, ids)
	}
	return out
}

// uuidCond turns a UUID filter on the id column col into a condition.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	id := entity.NewID[K]
	anyOf := func(ids []uuid.UUID) []search.Cond {
		out := make([]search.Cond, len(ids))
		for i, v := range ids {
			out[i] = search.Eq(col, id(v))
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
		cs = append(cs, search.Or(anyOf(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(anyOf(f.NotIn)...)))
	}
	return search.And(cs...)
}

// enumCond turns an enum filter on col into a condition. A column that may be NULL
// (nullable) matches a not condition on its NULL rows too.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
	anyOf := func(vs []T) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = search.Eq(col, string(v))
		}
		return search.Or(cs...)
	}
	not := func(c search.Cond) search.Cond {
		if nullable {
			return search.Or(search.IsNull(col), search.Not(c))
		}
		return search.Not(c)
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
		return search.Or()
	}
	return search.And(cs...)
}
