package registrystore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the servers of the whole table (a superadmin or a monitor). A filter
// with no state condition, nested ones included, returns the ready servers only. It reads
// from the standby when the standby replayed the write positions of the request. A read
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in containerregistry.SearchInput) (query.Result[containerregistry.Registry], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// withDefaultState adds the condition state = ready to a filter that names no state.
func (s *Store) withDefaultState(f containerregistry.Filter) search.Cond {
	where := s.filterCond(f)
	if f.HasState() {
		return where
	}
	return search.And(where, search.Eq(schema.ContainerRegistriesState, string(lifecycle.StateReady)))
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func (s *Store) filterCond(f containerregistry.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.ContainerRegistriesID, *f.EntityID))
	}
	if f.RegistryName != nil {
		cs = append(cs, search.Match(schema.ContainerRegistriesRegistryName, *f.RegistryName))
	}
	if f.URL != nil {
		cs = append(cs, search.Match(schema.ContainerRegistriesURL, *f.URL))
	}
	if f.SslVerify != nil {
		cs = append(cs, search.Eq(schema.ContainerRegistriesSslVerify, *f.SslVerify))
	}
	if f.Type != nil {
		cs = append(cs, search.Match(schema.ContainerRegistriesType, *f.Type))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.ContainerRegistriesState, f.State, false))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.ContainerRegistriesDesiredState, f.DesiredState, true))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ContainerRegistriesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ContainerRegistriesUpdatedAt, *f.UpdatedAt))
	}
	if len(f.Settings) > 0 {
		cs = append(cs, search.SettingsContains(
			search.SettingsColumns{Name: schema.ContainerRegistriesType, Settings: settingsColumn},
			search.SettingsFilter{Keys: s.queryKeys, Name: typeNameOf(f.Type), Conds: f.Settings},
		))
	}
	if f.Namespaces != nil {
		cs = append(cs, namespaceRelationCond(*f.Namespaces))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(containerregistry.Type(), *f.Labels))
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

// typeNameOf is the type name an equality condition on the type names, nil when the filter
// has none.
func typeNameOf(f *query.StringFilter) *entityext.Name {
	if f == nil || f.Equals == nil {
		return nil
	}
	n, err := entityext.ParseName(*f.Equals)
	if err != nil {
		return nil
	}
	return &n
}

func (s *Store) filterConds(fs []containerregistry.Filter) []search.Cond {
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

// GlobalAggregate computes the servers of the whole table in total and for each group (a
// superadmin or a monitor, the gate of GlobalSearch). The filter is that of GlobalSearch, so
// the count of the total is the total of a search with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in containerregistry.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in containerregistry.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: containerregistry.AggregateOperation()}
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

func aggregateGroups(in []query.Group[containerregistry.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Interval != nil || g.Timezone != nil {
			return nil, invalidSearch("a group of a container registry takes no interval or time zone")
		}
		switch g.Field {
		case containerregistry.GroupType:
			out[i] = search.TextGroup(schema.ContainerRegistriesType)
		case containerregistry.GroupState:
			out[i] = search.TextGroup(schema.ContainerRegistriesState)
		default:
			return nil, invalidSearch("unknown group field")
		}
	}
	return out, nil
}

func aggregateOrder(in containerregistry.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		switch o.Field {
		case containerregistry.PartType:
			idx, err := groupKeyIndex(in.GroupBy, containerregistry.GroupType)
			if err != nil {
				return nil, err
			}
			ao.By, ao.Index = query.ByKey, idx
		case containerregistry.PartState:
			idx, err := groupKeyIndex(in.GroupBy, containerregistry.GroupState)
			if err != nil {
				return nil, err
			}
			ao.By, ao.Index = query.ByKey, idx
		case containerregistry.PartCount:
			ao.By = query.ByCount
		default:
			return nil, invalidSearch("unknown order part")
		}
		out[i] = ao
	}
	return out, nil
}

func groupKeyIndex(groups []query.Group[containerregistry.GroupField], f containerregistry.GroupField) (int, error) {
	for i, g := range groups {
		if g.Field == f {
			return i, nil
		}
	}
	return 0, invalidSearch("an order by a group key needs the field in groupBy")
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(containerregistry.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
