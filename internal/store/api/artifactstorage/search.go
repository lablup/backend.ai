package artifactstoragestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the storages of the whole table (a superadmin or a monitor). It reads
// from the standby when the standby replayed the write positions of the request. A read
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in artifactstorage.SearchInput) (query.Result[artifactstorage.Storage], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func (s *Store) filterCond(f artifactstorage.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, idCond(schema.ArtifactStoragesID, *f.EntityID, false))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.ArtifactStoragesName, *f.Name))
	}
	if f.Type != nil {
		cs = append(cs, search.Match(schema.ArtifactStoragesType, *f.Type))
	}
	if f.StorageProxyName != nil {
		cs = append(cs, search.Match(schema.ArtifactStoragesStorageProxyName, *f.StorageProxyName))
	}
	if f.CredentialID != nil {
		cs = append(cs, idCond(schema.ArtifactStoragesCredentialID, *f.CredentialID, true))
	}
	if f.IsDefault != nil {
		cs = append(cs, search.Eq(schema.ArtifactStoragesIsDefault, *f.IsDefault))
	}
	if len(f.Settings) > 0 {
		cs = append(cs, search.SettingsContains(
			search.SettingsColumns{Name: schema.ArtifactStoragesType, Settings: settingsColumn},
			search.SettingsFilter{Keys: s.registry, Name: typeNameOf(f.Type), Conds: f.Settings},
		))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactStoragesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactStoragesUpdatedAt, *f.UpdatedAt))
	}
	if f.Namespaces != nil {
		cs = append(cs, namespaceRelationCond(*f.Namespaces))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(artifactstorage.Type(), *f.Labels))
	}
	if f.And != nil {
		cs = append(cs, search.And(allConds(f.And, s.filterCond)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(allConds(f.Or, s.filterCond)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(allConds(f.Not, s.filterCond)...)))
	}
	return search.And(cs...)
}

// typeNameOf is the entity extension name an equality condition on the type names, nil when
// the filter has none.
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

// namespaceChildCond is the condition of a matching mode on the namespaces. A mode with no
// condition is invalid.
func namespaceChildCond(f artifactstorage.NamespaceFilter) search.Cond {
	if f.IsEmpty() {
		return search.Invalid("some, every and none of a relation filter need at least one condition")
	}
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, idCond(schema.StorageNamespacesID, *f.EntityID, false))
	}
	if f.ArtifactStorageID != nil {
		cs = append(cs, idCond(schema.StorageNamespacesArtifactStorageID, *f.ArtifactStorageID, false))
	}
	if f.Namespace != nil {
		cs = append(cs, search.Match(schema.StorageNamespacesNamespace, *f.Namespace))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.StorageNamespacesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.StorageNamespacesUpdatedAt, *f.UpdatedAt))
	}
	return search.And(cs...)
}

// namespaceRelationCond turns the condition of a storage search on the namespaces of the
// storage into a condition on the storage: some is an Exists, none its negation, every the
// negation of an Exists of the namespaces that do not match, so a storage with no namespace
// satisfies it, and exists tells whether there is a namespace at all.
func namespaceRelationCond(r artifactstorage.NamespaceRelationFilter) search.Cond {
	join := schema.StorageNamespacesArtifactStorageID
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, search.Exists(join, namespaceChildCond(*r.Some)))
	}
	if r.None != nil {
		cs = append(cs, search.Not(search.Exists(join, namespaceChildCond(*r.None))))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(search.Exists(join, search.Not(namespaceChildCond(*r.Every)))))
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

// GlobalAggregate computes the storages of the whole table in total and for each group (a
// superadmin or a monitor, the gate of GlobalSearch). The filter is that of GlobalSearch, so
// the count of the total is the total of a search with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in artifactstorage.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in artifactstorage.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: artifactstorage.AggregateOperation()}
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
		Where:  r.s.filterCond(r.in.Filter),
		Groups: groups,
		Order:  order,
		Limit:  r.in.Limit,
	})
}

// aggregateGroups maps the group fields of a request to the columns. A time field needs an
// interval and a time zone, and the type takes neither.
func aggregateGroups(in []query.Group[artifactstorage.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Field.IsTime() != (g.Interval != nil) || g.Field.IsTime() != (g.Timezone != nil) {
			return nil, invalidSearch("a time group takes an interval and a time zone, and any other group takes neither")
		}
		switch g.Field {
		case artifactstorage.GroupType:
			out[i] = search.TextGroup(schema.ArtifactStoragesType)
		case artifactstorage.GroupCreatedAt:
			out[i] = search.TimeGroup(schema.ArtifactStoragesCreatedAt, *g.Interval, *g.Timezone)
		case artifactstorage.GroupUpdatedAt:
			out[i] = search.TimeGroup(schema.ArtifactStoragesUpdatedAt, *g.Interval, *g.Timezone)
		default:
			return nil, invalidSearch("unknown group field")
		}
	}
	return out, nil
}

func aggregateOrder(in artifactstorage.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		var field artifactstorage.GroupField
		switch o.Field {
		case artifactstorage.PartType:
			field = artifactstorage.GroupType
		case artifactstorage.PartCreatedAt:
			field = artifactstorage.GroupCreatedAt
		case artifactstorage.PartUpdatedAt:
			field = artifactstorage.GroupUpdatedAt
		case artifactstorage.PartCount:
			ao.By = query.ByCount
			out[i] = ao
			continue
		default:
			return nil, invalidSearch("unknown order part")
		}
		idx, err := groupKeyIndex(in.GroupBy, field)
		if err != nil {
			return nil, err
		}
		ao.By, ao.Index = query.ByKey, idx
		out[i] = ao
	}
	return out, nil
}

func groupKeyIndex(groups []query.Group[artifactstorage.GroupField], f artifactstorage.GroupField) (int, error) {
	for i, g := range groups {
		if g.Field == f {
			return i, nil
		}
	}
	return 0, invalidSearch("an order by a group key needs the field in groupBy")
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(artifactstorage.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
