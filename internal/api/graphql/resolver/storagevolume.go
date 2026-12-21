package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/storagevolumeapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
)

// storageVolumeResolvers is the part of the Resolver the StorageVolume resolvers read: its Ops
// and its node loaders.
type storageVolumeResolvers struct {
	// StorageVolumes runs the operations of the storage volume.
	StorageVolumes storagevolumeapi.Ops
}

// UseStorageVolumes sets the Ops of the storage volume.
func (r *Resolver) UseStorageVolumes(ops storagevolumeapi.Ops) { r.StorageVolumes = ops }

func (*storageVolumeResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[storageVolumeTypeName] = dataloadgen.NewLoader(r.storageVolumeNodes, opts...)
}

// storageVolumeTypeName is the GraphQL type name of a storage volume, the type name of its
// Relay id.
const storageVolumeTypeName = "StorageVolume"

// storageGroupNodeType is the GraphQL type name of the storage group a volume belongs to.
const storageGroupNodeType = "StorageGroup"

func storageVolumeID(id uuid.UUID) entity.StorageVolumeID {
	return entity.NewID[entity.StorageVolumeKind](id)
}

func storageVolumeIDs(ids []uuid.UUID) []entity.StorageVolumeID {
	out := make([]entity.StorageVolumeID, len(ids))
	for i, id := range ids {
		out[i] = storageVolumeID(id)
	}
	return out
}

func storageVolumeNode(v storagevolume.Volume) *gen.StorageVolume {
	exposure := make([]gen.StorageVolumeUsageField, len(v.UsageExposure))
	for i, f := range v.UsageExposure {
		exposure[i] = gen.StorageVolumeUsageField(strings.ToUpper(string(f)))
	}
	out := &gen.StorageVolume{
		ID:                      compat.EncodeID(storageVolumeTypeName, v.ID),
		EntityID:                v.ID.UUID(),
		Name:                    v.Name,
		StatusStaleAfterSeconds: int(v.StatusStaleAfter.Seconds()),
		UsageExposure:           exposure,
		State:                   gen.StorageVolumeState(strings.ToUpper(string(v.State))),
		DeletedAt:               v.DeletedAt,
		CreatedAt:               v.CreatedAt,
		UpdatedAt:               v.UpdatedAt,
	}
	if v.StorageBackendID != nil {
		id := v.StorageBackendID.UUID()
		out.StorageBackendID = &id
	}
	if v.StorageGroupID != nil {
		id := v.StorageGroupID.UUID()
		out.StorageGroupID = &id
	}
	return out
}

func storageVolumePage(res query.Result[storagevolume.Volume]) *gen.StorageVolumePage {
	out := &gen.StorageVolumePage{Items: make([]*gen.StorageVolume, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, storageVolumeNode(v))
	}
	return out
}

func storageVolumePayload(res query.Partial[entity.StorageVolumeID, storagevolume.Volume]) *gen.PartialBulkStorageVolumePayload {
	out := &gen.PartialBulkStorageVolumePayload{
		Successes: make([]*gen.StorageVolume, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, storageVolumeNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: storagevolumeapi.FailureMessage(f.Err)})
	}
	return out
}

// storageVolumeUpdateInput converts an update input. A field left out is omitted; a storage
// group sent as null is detached.
func storageVolumeUpdateInput(in gen.UpdateStorageVolumeInput) storagevolume.UpdateInput {
	var out storagevolume.UpdateInput
	if in.StatusStaleAfterSeconds != nil {
		out.StatusStaleAfterSeconds = patch.Set(*in.StatusStaleAfterSeconds)
	}
	if in.UsageExposure != nil {
		fields := make([]storagevolume.UsageField, len(in.UsageExposure))
		for i, f := range in.UsageExposure {
			fields[i] = storagevolume.UsageField(strings.ToLower(string(f)))
		}
		out.UsageExposure = patch.Set(fields)
	}
	if v, ok := in.StorageGroupID.ValueOK(); ok {
		if v == nil {
			out.StorageGroupID = patch.Null[entity.StorageGroupID]()
		} else {
			out.StorageGroupID = patch.Set(entity.NewID[entity.StorageGroupKind](*v))
		}
	}
	return out
}

func storageVolumeOrders(keys []*gen.StorageVolumeOrderBy) []query.Order[storagevolume.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[storagevolume.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field storagevolume.OrderField
			dir   *gen.OrderDirection
		}{
			{storagevolume.OrderCreatedAt, k.CreatedAt}, {storagevolume.OrderUpdatedAt, k.UpdatedAt},
			{storagevolume.OrderName, k.Name}, {storagevolume.OrderDeletedAt, k.DeletedAt},
		} {
			if e.dir != nil {
				out = append(out, query.Order[storagevolume.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func plainStorageVolumeFilter(f gen.StorageVolumeFilter) storagevolume.Filter {
	out := storagevolume.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), StorageBackendID: uuidFilter(f.StorageBackendID),
		StorageGroupID: uuidFilter(f.StorageGroupID),
		CreatedAt:      timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt), DeletedAt: timeFilter(f.DeletedAt),
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.StorageVolumeState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	return out
}

func adminStorageVolumeFilter(f gen.AdminStorageVolumeFilter) storagevolume.Filter {
	out := plainStorageVolumeFilter(gen.StorageVolumeFilter{
		EntityID: f.EntityID, Name: f.Name, StorageBackendID: f.StorageBackendID, StorageGroupID: f.StorageGroupID,
		State: f.State, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, DeletedAt: f.DeletedAt,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	for _, m := range []struct {
		dst *[]storagevolume.Filter
		src []*gen.AdminStorageVolumeFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		if m.src == nil {
			continue
		}
		list := make([]storagevolume.Filter, len(m.src))
		for i, n := range m.src {
			list[i] = adminStorageVolumeFilter(*n)
		}
		*m.dst = list
	}
	return out
}

// storageVolumeSearchInput converts the arguments of a search.
func storageVolumeSearchInput(ctx context.Context, orderBy []*gen.StorageVolumeOrderBy, limit, offset *int) (storagevolume.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return storagevolume.SearchInput{}, err
	}
	in := storagevolume.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if orderBy != nil {
		in.Order = storageVolumeOrders(orderBy)
	}
	return in, nil
}

// storageVolumeGroups returns the group fields a request sets, in the fixed order state,
// storage_backend_id.
func storageVolumeGroups(g *gen.StorageVolumeGroupBy) ([]storagevolume.Group, error) {
	if g == nil {
		return nil, nil
	}
	var out []storagevolume.Group
	if g.State != nil {
		if g.State.IncludeEmpty != nil && *g.State.IncludeEmpty {
			return nil, storagevolumeapi.InvalidFilter(storagevolumeapi.UnsupportedIncludeEmpty)
		}
		out = append(out, storagevolume.Group{Field: storagevolume.GroupState})
	}
	if g.StorageBackendID != nil {
		out = append(out, storagevolume.Group{
			Field:       storagevolume.GroupStorageBackendID,
			WithoutNull: g.StorageBackendID.IncludeNull != nil && !*g.StorageBackendID.IncludeNull,
		})
	}
	return out, nil
}

func storageVolumeAggregateOrders(keys []*gen.StorageVolumeAggregateOrderBy) []query.Order[storagevolume.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[storagevolume.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part storagevolume.AggregatePart
			dir  *gen.OrderDirection
		}{
			{storagevolume.PartState, k.State}, {storagevolume.PartStorageBackendID, k.StorageBackendID},
			{storagevolume.PartCount, k.Count},
		} {
			if e.dir != nil {
				out = append(out, query.Order[storagevolume.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func storageVolumeAggregate(groups []storagevolume.Group, res query.AggregateResult) *gen.StorageVolumeAggregate {
	out := &gen.StorageVolumeAggregate{
		Total:  &gen.StorageVolumeAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.StorageVolumeAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, &gen.StorageVolumeAggregateGroup{Key: storageVolumeGroupKey(groups, g.Keys), Count: g.Values.Count})
	}
	return out
}

// storageVolumeGroupKey puts the keys of a group on the fields of the request; a field not in
// the request is null.
func storageVolumeGroupKey(groups []storagevolume.Group, keys []query.GroupKey) *gen.StorageVolumeGroupKey {
	out := &gen.StorageVolumeGroupKey{}
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case storagevolume.GroupState:
			if k.Text != nil {
				s := gen.StorageVolumeState(strings.ToUpper(*k.Text))
				out.State = &s
			}
		case storagevolume.GroupStorageBackendID:
			out.StorageBackendID = k.UUID
		}
	}
	return out
}

// storageVolumeMyPermissions converts the permissions the acting user holds on volumes.
func storageVolumeMyPermissions(list []storagevolume.MyPermission) []*gen.MyStorageVolumePermission {
	out := make([]*gen.MyStorageVolumePermission, len(list))
	for i, m := range list {
		perms := make([]gen.StorageVolumePermission, len(m.Permissions))
		for j, p := range m.Permissions {
			perms[j] = gen.StorageVolumePermission(strings.ToUpper(p.Name()))
		}
		out[i] = &gen.MyStorageVolumePermission{StorageVolumeID: m.VolumeID.UUID(), Name: m.Name, Permissions: perms}
	}
	return out
}

// storageVolumeNodes is the batch function of the StorageVolume loader: it reads the volumes of
// keys in one bulk get and answers one node per key, in the order of keys. A volume that is
// missing or unreadable is a nil node and no error.
func (r *Resolver) storageVolumeNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	return r.storageVolumeNodesWith(ctx, keys, r.StorageVolumes.BulkGet)
}

// storageVolumeNodesByGroup is storageVolumeNodes with the READ of the storage group of each
// volume deciding in place of the READ of the volume (`VFolder.storageVolume`).
func (r *Resolver) storageVolumeNodesByGroup(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	return r.storageVolumeNodesWith(ctx, keys, r.StorageVolumes.BulkGetByStorageGroup)
}

func (r *Resolver) storageVolumeNodesWith(
	ctx context.Context, keys []nodeKey,
	read func(context.Context, []entity.StorageVolumeID) (query.Partial[entity.StorageVolumeID, storagevolume.Volume], error),
) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.StorageVolumeID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, storageVolumeID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := read(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.StorageVolume, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = storageVolumeNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// storageVolumeLists is the loader of `StorageBackend.storageVolumes`; its arguments are the
// list input with no backends.
type storageVolumeLists = listLoader[uuid.UUID, storagevolume.ListInput, *gen.StorageVolumePage]

// storageVolumesRead reads the volumes under the storage backends of parents with one list,
// one page for each backend.
func (r *Resolver) storageVolumesRead(ctx context.Context, parents []uuid.UUID, args storagevolume.ListInput) (listPages[uuid.UUID, *gen.StorageVolumePage], error) {
	args.Backends = make([]entity.StorageBackendID, len(parents))
	for i, p := range parents {
		args.Backends[i] = storageBackendID(p)
	}
	lists, err := r.StorageVolumes.ListUnderBackends(ctx, args)
	if err != nil {
		return listPages[uuid.UUID, *gen.StorageVolumePage]{}, err
	}
	out := listPages[uuid.UUID, *gen.StorageVolumePage]{Pages: make(map[uuid.UUID]*gen.StorageVolumePage, len(lists))}
	for _, l := range lists {
		out.Pages[l.BackendID.UUID()] = storageVolumePage(l.Page)
	}
	return out, nil
}

// storageVolumesUnder returns the page of the volumes under one storage backend, through the
// loader of the request.
func (r *Resolver) storageVolumesUnder(ctx context.Context, parent uuid.UUID, filter *gen.StorageVolumeFilter, orderBy []*gen.StorageVolumeOrderBy, limit, offset *int) (*gen.StorageVolumePage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := storagevolume.ListInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = plainStorageVolumeFilter(*filter)
	}
	if orderBy != nil {
		in.Order = storageVolumeOrders(orderBy)
	}
	name, err := argsName(struct {
		Filter  *gen.StorageVolumeFilter
		OrderBy []*gen.StorageVolumeOrderBy
		Limit   *int
		Offset  *int
		Skip    query.Skip
	}{filter, orderBy, limit, offset, in.Skip})
	if err != nil {
		return nil, err
	}
	return r.loadersOf(ctx).storageVolumes.load(ctx, parent, name, in)
}

// storageVolumesInGroup returns the page of the volumes of one storage group.
func (r *Resolver) storageVolumesInGroup(ctx context.Context, group uuid.UUID, filter *gen.StorageVolumeFilter, orderBy []*gen.StorageVolumeOrderBy, limit, offset *int) (*gen.StorageVolumePage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := storagevolume.GroupListInput{Groups: []entity.StorageGroupID{storageGroupID(group)}, Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = plainStorageVolumeFilter(*filter)
	}
	if orderBy != nil {
		in.Order = storageVolumeOrders(orderBy)
	}
	lists, err := r.StorageVolumes.ListUnderStorageGroups(ctx, in)
	if err != nil {
		return nil, err
	}
	return storageVolumePage(lists[0].Page), nil
}
