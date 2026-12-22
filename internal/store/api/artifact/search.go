package artifactstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/entity"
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

// GlobalSearch searches the artifacts of the whole table (a superadmin or a monitor). A filter
// with no state condition, nested ones included, returns the ready artifacts only. It reads
// from the standby when the standby replayed the write positions of the request. A read
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in artifact.SearchInput) (query.Result[artifact.Artifact], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// withDefaultState adds the condition state = ready to a filter that names no state.
func (s *Store) withDefaultState(f artifact.Filter) search.Cond {
	where := s.filterCond(f)
	if f.HasState() {
		return where
	}
	return search.And(where, search.Eq(schema.ArtifactsState, string(lifecycle.StateReady)))
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func (s *Store) filterCond(f artifact.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.ArtifactsID, *f.EntityID, false, entity.NewID[entity.ArtifactKind]))
	}
	if f.Type != nil {
		cs = append(cs, enumCond(schema.ArtifactsType, f.Type, false))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.ArtifactsName, *f.Name))
	}
	if f.RegistryID != nil {
		cs = append(cs, uuidCond(schema.ArtifactsRegistryID, *f.RegistryID, false, entity.NewID[entity.ArtifactRegistryKind]))
	}
	if f.SourceRegistryType != nil {
		cs = append(cs, search.MatchNullable(schema.ArtifactsSourceRegistryType, *f.SourceRegistryType))
	}
	if f.Readonly != nil {
		cs = append(cs, search.Eq(schema.ArtifactsReadonly, *f.Readonly))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.ArtifactsState, f.State, false))
	}
	if f.ScannedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactsScannedAt, *f.ScannedAt))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactsUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(artifact.Type(), *f.Labels))
	}
	if f.Registry != nil {
		cs = append(cs, s.registryRelation().Cond(*f.Registry))
	}
	if f.Revisions != nil {
		cs = append(cs, revisionRelation().Cond(*f.Revisions))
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

func (s *Store) filterConds(fs []artifact.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = s.filterCond(f)
	}
	return out
}

// uuidCond turns a UUID filter on the typed id column col into a condition. The not operators
// of a column that may be NULL match its NULL rows too.
func uuidCond[T search.TypedID](col schema.Col[T], f query.UUIDFilter, nullable bool, conv func(uuid.UUID) T) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, conv(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, negate(col, search.Eq(col, conv(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In, conv)...))
	}
	if f.NotIn != nil {
		cs = append(cs, negate(col, search.Or(uuidConds(col, f.NotIn, conv)...), nullable))
	}
	return search.And(cs...)
}

func uuidConds[T search.TypedID](col schema.Col[T], ids []uuid.UUID, conv func(uuid.UUID) T) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, conv(id))
	}
	return out
}

// enumCond turns an enum filter on col into a condition.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, negate(col, search.Eq(col, string(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, enumAnyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, negate(col, enumAnyOf(col, f.NotIn), nullable))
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

// negate is the not of c on col: a column that may be NULL matches its NULL rows too.
func negate[T any](col schema.Col[T], c search.Cond, nullable bool) search.Cond {
	if nullable {
		return search.NotOrNull(col, c)
	}
	return search.Not(c)
}

// ListByRegistry reads one page of the artifacts under each registry of in.Registries in one
// statement: the filter, the order, the page and the skip apply to each registry on its own.
// The permission is asked of each registry (READ), and a registry the acting user may not read
// is in Failed with Forbidden. An artifact the acting user may not read is left out, as if it
// did not exist, before the page is cut. A filter with no state condition returns the ready
// artifacts only. It reads from the standby when the standby replayed the write positions of
// the request and records no audit entry.
func (s *Store) ListByRegistry(ctx context.Context, in artifact.RegistryListInput) (query.Partial[entity.ArtifactRegistryID, artifact.RegistryList], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, registryListRead{s: s, in: in})
}

type registryListRead struct {
	s  *Store
	in artifact.RegistryListInput
}

func (registryListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: artifact.ListOperation()}
}

func (registryListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r registryListRead) Parents() []entity.ArtifactRegistryID { return r.in.Registries }

func (r registryListRead) Targets(ctx context.Context, tx pgx.Tx, parents []entity.ArtifactRegistryID) ([]entity.RuntimeID, error) {
	found, err := r.s.q.ListArtifactsOfRegistries(ctx, tx, registryUUIDs(parents))
	if err != nil {
		return nil, db.TranslateError(err, artifact.Type(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(found))
	for i, id := range found {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r registryListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.ArtifactRegistryID, readable pipeline.Readable) ([]artifact.RegistryList, error) {
	s, in := r.s, r.in
	where := s.withDefaultState(in.Filter)
	if !readable.All {
		ids := make([]entity.ArtifactID, 0, len(readable.IDs))
		for _, id := range readable.IDs {
			a, err := entity.As[entity.ArtifactKind](id)
			if err != nil {
				return nil, err
			}
			ids = append(ids, a)
		}
		where = search.And(where, search.In(schema.ArtifactsID, ids))
	}
	order := in.Order
	if order == nil {
		order = []query.Order[artifact.OrderField]{{Field: artifact.OrderCreatedAt, Direction: query.Desc}}
	}
	resolved, err := search.Resolve(s.spec, s.orders, order)
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, s.searcher, tx, search.Partition[artifact.Artifact, entity.ArtifactRegistryID]{
		Parents:   parents,
		Column:    schema.ArtifactsRegistryID,
		Query:     search.Query{Where: where, Order: resolved, Page: in.Page, Columns: artifactColumns(), Skip: in.Skip},
		ParentKey: artifactRegistry{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]artifact.RegistryList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[artifact.Artifact]{Items: []artifact.Artifact{}}
		}
		out[i] = artifact.RegistryList{RegistryID: p, Page: page}
	}
	return out, nil
}

// artifactRegistry names the registry of an artifact row of a partitioned search.
type artifactRegistry struct{}

func (artifactRegistry) ParentOf(a artifact.Artifact) entity.ArtifactRegistryID { return a.RegistryID }

// GlobalAggregate computes the artifacts of the whole table in total and for each group (a
// superadmin or a monitor, the gate of GlobalSearch). The filter is that of GlobalSearch, so
// the count of the total is the total of a search with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in artifact.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

type aggregateRead struct {
	s  *Store
	in artifact.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: artifact.AggregateOperation()}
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

func aggregateGroups(in []query.Group[artifact.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Interval != nil || g.Timezone != nil {
			return nil, invalidSearch("a group of an artifact takes no interval or time zone")
		}
		switch g.Field {
		case artifact.GroupType:
			out[i] = search.TextGroup(schema.ArtifactsType)
		case artifact.GroupState:
			out[i] = search.TextGroup(schema.ArtifactsState)
		case artifact.GroupRegistryID:
			out[i] = search.IDGroup(schema.ArtifactsRegistryID)
		default:
			return nil, invalidSearch("unknown group field")
		}
	}
	return out, nil
}

func aggregateOrder(in artifact.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		var field artifact.GroupField
		switch o.Field {
		case artifact.PartType:
			field = artifact.GroupType
		case artifact.PartState:
			field = artifact.GroupState
		case artifact.PartRegistryID:
			field = artifact.GroupRegistryID
		case artifact.PartCount:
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

func groupKeyIndex(groups []query.Group[artifact.GroupField], f artifact.GroupField) (int, error) {
	for i, g := range groups {
		if g.Field == f {
			return i, nil
		}
	}
	return 0, invalidSearch("an order by a group key needs the field in groupBy")
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(artifact.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
