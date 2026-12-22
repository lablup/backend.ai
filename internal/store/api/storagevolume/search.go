package storagevolumestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the volumes of the whole table (a superadmin or a monitor). A filter
// with no state condition, nested ones included, returns the ready volumes only. It reads from
// the standby when the standby replayed the write positions of the request. A read records no
// audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in storagevolume.SearchInput) (query.Result[storagevolume.Volume], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// withDefaultState adds the condition state = ready to a filter that names no state.
func (s *Store) withDefaultState(f storagevolume.Filter) search.Cond {
	where := filterCond(f)
	if f.HasState() {
		return where
	}
	return search.And(where, search.Eq(schema.StorageVolumesState, string(lifecycle.StateReady)))
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f storagevolume.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, idCond(schema.StorageVolumesID, *f.EntityID, false))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.StorageVolumesName, *f.Name))
	}
	if f.StorageBackendID != nil {
		cs = append(cs, idCond(schema.StorageVolumesStorageBackendID, *f.StorageBackendID, true))
	}
	if f.StorageGroupID != nil {
		cs = append(cs, idCond(schema.StorageVolumesStorageGroupID, *f.StorageGroupID, true))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.StorageVolumesState, f.State, false))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.StorageVolumesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.StorageVolumesUpdatedAt, *f.UpdatedAt))
	}
	if f.DeletedAt != nil {
		cs = append(cs, search.TimeNullable(schema.StorageVolumesDeletedAt, *f.DeletedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(storagevolume.Type(), *f.Labels))
	}
	if f.And != nil {
		cs = append(cs, search.And(allConds(f.And, filterCond)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(allConds(f.Or, filterCond)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(allConds(f.Not, filterCond)...)))
	}
	return search.And(cs...)
}

// GlobalAggregate computes the volumes of the whole table in total and for each group (a
// superadmin or a monitor, the gate of GlobalSearch). The filter is that of GlobalSearch, so
// the count of the total is the total of a search with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in storagevolume.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in storagevolume.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: storagevolume.AggregateOperation()}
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

func aggregateGroups(in []storagevolume.Group) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		switch g.Field {
		case storagevolume.GroupState:
			out[i] = search.TextGroup(schema.StorageVolumesState)
		case storagevolume.GroupStorageBackendID:
			out[i] = search.IDGroup(schema.StorageVolumesStorageBackendID)
		default:
			return nil, invalidSearch("unknown group field")
		}
		if g.WithoutNull {
			out[i] = out[i].WithoutNull()
		}
	}
	return out, nil
}

func aggregateOrder(in storagevolume.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		var field storagevolume.GroupField
		switch o.Field {
		case storagevolume.PartState:
			field = storagevolume.GroupState
		case storagevolume.PartStorageBackendID:
			field = storagevolume.GroupStorageBackendID
		case storagevolume.PartCount:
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

func groupKeyIndex(groups []storagevolume.Group, f storagevolume.GroupField) (int, error) {
	for i, g := range groups {
		if g.Field == f {
			return i, nil
		}
	}
	return 0, invalidSearch("an order by a group key needs the field in groupBy")
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(storagevolume.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// ListUnderBackends reads one page of the volumes under each backend of in.Backends in one
// statement: the filter, the page and the skip apply to each backend on its own. A filter with
// no state condition returns the ready volumes only. The bit for the volume type is asked in
// each backend as a scope, and a backend in which it is refused has an empty page. It reads
// from the standby when the standby replayed the write positions of the request and records no
// audit entry.
func (s *Store) ListUnderBackends(ctx context.Context, in storagevolume.ListInput) ([]storagevolume.BackendList, error) {
	return pipeline.ReadScopeEach(ctx, s.std.Pipeline, backendListRead{s: s, in: in})
}

// backendListRead is the read of ListUnderBackends.
type backendListRead struct {
	s  *Store
	in storagevolume.ListInput
}

func (backendListRead) Requirement() rbac.ScopeEachRequirement {
	return rbac.ScopeEachRequirement{Op: storagevolume.ListOperation()}
}

func (backendListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r backendListRead) Parents() []entity.StorageBackendID { return r.in.Backends }

func (backendListRead) Empty(parent entity.StorageBackendID) storagevolume.BackendList {
	return storagevolume.BackendList{BackendID: parent, Page: query.Result[storagevolume.Volume]{Items: []storagevolume.Volume{}}}
}

func (r backendListRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) ([]storagevolume.BackendList, error) {
	s := r.s
	parents := make([]entity.StorageBackendID, len(g.Scopes))
	for i, sc := range g.Scopes {
		id, err := entity.As[entity.StorageBackendKind](sc)
		if err != nil {
			return nil, errcode.NewEntity(storagevolume.Type(), errcode.Search, errcode.Internal).Wrap(err)
		}
		parents[i] = id
	}
	q, err := s.searchQuery(storagevolume.SearchInput{Filter: r.in.Filter, Order: r.in.Order, Page: r.in.Page, Skip: r.in.Skip})
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, s.searcher, tx, search.Partition[storagevolume.Volume, entity.StorageBackendID]{
		Parents:   parents,
		Column:    schema.StorageVolumesStorageBackendID,
		Query:     q,
		ParentKey: volumeBackend{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]storagevolume.BackendList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[storagevolume.Volume]{Items: []storagevolume.Volume{}}
		}
		out[i] = storagevolume.BackendList{BackendID: p, Page: page}
	}
	return out, nil
}

// volumeBackend names the backend of a volume row of a partitioned search. A volume with no
// backend is not in the search.
type volumeBackend struct{}

func (volumeBackend) ParentOf(v storagevolume.Volume) entity.StorageBackendID {
	if v.StorageBackendID == nil {
		return entity.StorageBackendID{}
	}
	return *v.StorageBackendID
}

// ListUnderStorageGroups reads one page of the volumes under each storage group of
// in.Groups in one statement, the way ListUnderBackends does for backends.
func (s *Store) ListUnderStorageGroups(ctx context.Context, in storagevolume.GroupListInput) ([]storagevolume.StorageGroupList, error) {
	return pipeline.ReadScopeEach(ctx, s.std.Pipeline, groupListRead{s: s, in: in})
}

// groupListRead is the read of ListUnderStorageGroups.
type groupListRead struct {
	s  *Store
	in storagevolume.GroupListInput
}

func (groupListRead) Requirement() rbac.ScopeEachRequirement {
	return rbac.ScopeEachRequirement{Op: storagevolume.ListUnderGroupsOperation()}
}

func (groupListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r groupListRead) Parents() []entity.StorageGroupID { return r.in.Groups }

func (groupListRead) Empty(parent entity.StorageGroupID) storagevolume.StorageGroupList {
	return storagevolume.StorageGroupList{StorageGroupID: parent, Page: query.Result[storagevolume.Volume]{Items: []storagevolume.Volume{}}}
}

func (r groupListRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) ([]storagevolume.StorageGroupList, error) {
	s := r.s
	parents := make([]entity.StorageGroupID, len(g.Scopes))
	for i, sc := range g.Scopes {
		id, err := entity.As[entity.StorageGroupKind](sc)
		if err != nil {
			return nil, errcode.NewEntity(storagevolume.Type(), errcode.Search, errcode.Internal).Wrap(err)
		}
		parents[i] = id
	}
	q, err := s.searchQuery(storagevolume.SearchInput{Filter: r.in.Filter, Order: r.in.Order, Page: r.in.Page, Skip: r.in.Skip})
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, s.searcher, tx, search.Partition[storagevolume.Volume, entity.StorageGroupID]{
		Parents:   parents,
		Column:    schema.StorageVolumesStorageGroupID,
		Query:     q,
		ParentKey: volumeStorageGroup{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]storagevolume.StorageGroupList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[storagevolume.Volume]{Items: []storagevolume.Volume{}}
		}
		out[i] = storagevolume.StorageGroupList{StorageGroupID: p, Page: page}
	}
	return out, nil
}

// volumeStorageGroup names the storage group of a volume row of a partitioned search. A
// volume with no storage group is not in the search.
type volumeStorageGroup struct{}

func (volumeStorageGroup) ParentOf(v storagevolume.Volume) entity.StorageGroupID {
	if v.StorageGroupID == nil {
		return entity.StorageGroupID{}
	}
	return *v.StorageGroupID
}
