package namespacestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the namespaces of the whole table (a superadmin or a monitor). A
// filter with no state condition, nested ones included, returns the ready namespaces only.
// It reads from the standby when the standby replayed the write positions of the request. A
// read records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in registrynamespace.SearchInput) (query.Result[registrynamespace.Namespace], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// withDefaultState adds the condition state = ready to a filter that names no state.
func (s *Store) withDefaultState(f registrynamespace.Filter) search.Cond {
	where := s.filterCond(f)
	if f.HasState() {
		return where
	}
	return search.And(where, search.Eq(schema.ContainerRegistryNamespacesState, string(lifecycle.StateReady)))
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func (s *Store) filterCond(f registrynamespace.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.ContainerRegistryNamespacesID, *f.EntityID))
	}
	if f.RegistryID != nil {
		cs = append(cs, uuidCond(schema.ContainerRegistryNamespacesRegistryID, *f.RegistryID))
	}
	if f.Namespace != nil {
		cs = append(cs, search.Match(schema.ContainerRegistryNamespacesNamespace, *f.Namespace))
	}
	if f.HasWebhookSecret != nil {
		has := search.Not(search.IsNull(schema.ContainerRegistryNamespacesWebhookSecretHash))
		if !*f.HasWebhookSecret {
			has = search.IsNull(schema.ContainerRegistryNamespacesWebhookSecretHash)
		}
		cs = append(cs, has)
	}
	if f.IsGlobal != nil {
		cs = append(cs, search.Eq(schema.ContainerRegistryNamespacesIsGlobal, *f.IsGlobal))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.ContainerRegistryNamespacesState, f.State, false))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.ContainerRegistryNamespacesDesiredState, f.DesiredState, true))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ContainerRegistryNamespacesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ContainerRegistryNamespacesUpdatedAt, *f.UpdatedAt))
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

func (s *Store) filterConds(fs []registrynamespace.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = s.filterCond(f)
	}
	return out
}

// uuidCond turns a UUID filter on the id column col into a condition.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	id := entity.NewID[K]
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, id(*f.NotEquals))))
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

// enumCond turns an enum filter on col into a condition. A column that may be NULL
// (nullable) matches a not condition on its NULL rows too.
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

// GlobalAggregate computes the namespaces of the whole table in total and for each group (a
// superadmin or a monitor, the gate of GlobalSearch). The filter is that of GlobalSearch, so
// the count of the total is the total of a search with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in registrynamespace.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in registrynamespace.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: registrynamespace.AggregateOperation()}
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
		Where:  r.s.withDefaultState(r.in.Filter),
		Groups: groups,
		Order:  order,
		Limit:  r.in.Limit,
	})
}

func aggregateGroups(in []query.Group[registrynamespace.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Interval != nil || g.Timezone != nil {
			return nil, invalidSearch("a group of a container registry namespace takes no interval or time zone")
		}
		switch g.Field {
		case registrynamespace.GroupRegistryID:
			out[i] = search.IDGroup(schema.ContainerRegistryNamespacesRegistryID)
		case registrynamespace.GroupState:
			out[i] = search.TextGroup(schema.ContainerRegistryNamespacesState)
		default:
			return nil, invalidSearch("unknown group field")
		}
	}
	return out, nil
}

func aggregateOrder(in registrynamespace.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		switch o.Field {
		case registrynamespace.PartRegistryID:
			idx, err := groupKeyIndex(in.GroupBy, registrynamespace.GroupRegistryID)
			if err != nil {
				return nil, err
			}
			ao.By, ao.Index = query.ByKey, idx
		case registrynamespace.PartState:
			idx, err := groupKeyIndex(in.GroupBy, registrynamespace.GroupState)
			if err != nil {
				return nil, err
			}
			ao.By, ao.Index = query.ByKey, idx
		case registrynamespace.PartCount:
			ao.By = query.ByCount
		default:
			return nil, invalidSearch("unknown order part")
		}
		out[i] = ao
	}
	return out, nil
}

func groupKeyIndex(groups []query.Group[registrynamespace.GroupField], f registrynamespace.GroupField) (int, error) {
	for i, g := range groups {
		if g.Field == f {
			return i, nil
		}
	}
	return 0, invalidSearch("an order by a group key needs the field in groupBy")
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(registrynamespace.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// ScopedSearch searches the namespaces related to the projects of scopes: a project stands
// for itself and a domain for its projects. The caller needs the READ of the namespaces in
// every scope. A filter with no state condition returns the ready namespaces only. It reads
// from the standby when the standby replayed the write positions of the request and records no
// audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []registrynamespace.Scope, in registrynamespace.SearchInput) (query.Result[registrynamespace.Namespace], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedRead{s: s, scopes: scopes, in: in})
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s      *Store
	scopes []registrynamespace.Scope
	in     registrynamespace.SearchInput
}

func (r scopedRead) Requirement() rbac.Requirement {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return rbac.ScopeRequirement{Op: registrynamespace.ScopedSearchOperation(), Scopes: ids}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[registrynamespace.Namespace], error) {
	var zero query.Result[registrynamespace.Namespace]
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return zero, err
	}
	scopes, err := r.s.expandDomains(ctx, tx, g.Scopes)
	if err != nil {
		return zero, err
	}
	if len(scopes) == 0 {
		return zero, nil
	}
	return r.s.searcher.Scoped(ctx, tx, scopes, q)
}

// expandDomains replaces each domain of scopes with the projects of the domain.
func (s *Store) expandDomains(ctx context.Context, tx pgx.Tx, scopes []entity.RuntimeID) ([]entity.RuntimeID, error) {
	domain := entity.DomainKind{}.Type()
	var domains []uuid.UUID
	out := make([]entity.RuntimeID, 0, len(scopes))
	for _, sc := range scopes {
		if sc.Type == domain {
			domains = append(domains, sc.UUID)
			continue
		}
		out = append(out, sc)
	}
	if len(domains) == 0 {
		return out, nil
	}
	projects, err := s.q.ListProjectsOfDomains(ctx, tx, domains)
	if err != nil {
		return nil, db.TranslateError(err, registrynamespace.Type(), errcode.Search)
	}
	for _, p := range projects {
		out = append(out, p.Runtime())
	}
	return out, nil
}
