package resolver

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/resourcepresetapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcepreset"
)

// resourcePresetTypeName is the GraphQL type name of a resource preset, the type name of its
// Relay id.
const resourcePresetTypeName = "ResourcePreset"

func resourcePresetID(id uuid.UUID) entity.ResourcePresetID {
	return entity.NewID[entity.ResourcePresetKind](id)
}

func resourcePresetIDs(ids []uuid.UUID) []entity.ResourcePresetID {
	out := make([]entity.ResourcePresetID, len(ids))
	for i, id := range ids {
		out[i] = resourcePresetID(id)
	}
	return out
}

func resourcePresetNode(v resourcepreset.ResourcePreset) *gen.ResourcePreset {
	out := &gen.ResourcePreset{
		ID:            compat.EncodeID(resourcePresetTypeName, v.ID),
		EntityID:      v.ID.UUID(),
		Name:          v.Name,
		SharedMemory:  v.SharedMemory,
		CreatedAt:     v.CreatedAt,
		UpdatedAt:     v.UpdatedAt,
		ResourceSlots: make([]*gen.ResourceSlotQuantity, len(v.ResourceSlots)),
	}
	for i, s := range v.ResourceSlots {
		out.ResourceSlots[i] = &gen.ResourceSlotQuantity{SlotName: s.Name, Quantity: scalar.Decimal(s.Quantity)}
	}
	if v.ResourceGroupID != nil {
		id := v.ResourceGroupID.UUID()
		out.ResourceGroupID = &id
	}
	return out
}

func resourcePresetSlots(in []*gen.ResourceSlotQuantityInput) []resourcepreset.Slot {
	out := make([]resourcepreset.Slot, len(in))
	for i, s := range in {
		out[i] = resourcepreset.Slot{Name: s.SlotName, Quantity: string(s.Quantity)}
	}
	return out
}

func resourcePresetPayload(res query.Partial[entity.ResourcePresetID, resourcepreset.ResourcePreset]) *gen.PartialBulkResourcePresetPayload {
	out := &gen.PartialBulkResourcePresetPayload{
		Successes: make([]*gen.ResourcePreset, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, resourcePresetNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: resourcepresetapi.FailureMessage(f.Err)})
	}
	return out
}

func resourcePresetPage(res query.Result[resourcepreset.ResourcePreset]) *gen.ResourcePresetPage {
	out := &gen.ResourcePresetPage{Items: make([]*gen.ResourcePreset, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, resourcePresetNode(v))
	}
	return out
}

func resourcePresetUpdateInput(in gen.UpdateResourcePresetInput) resourcepreset.UpdateInput {
	out := resourcepreset.UpdateInput{Name: in.Name}
	if in.ResourceSlots != nil {
		out.ResourceSlots = patch.Set(resourcePresetSlots(in.ResourceSlots))
	}
	if v, ok := in.SharedMemory.ValueOK(); ok {
		if v == nil {
			out.SharedMemory = patch.Null[int64]()
		} else {
			out.SharedMemory = patch.Set(*v)
		}
	}
	return out
}

func resourcePresetOrders(keys []*gen.ResourcePresetOrderBy) []query.Order[resourcepreset.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[resourcepreset.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[resourcepreset.OrderField]{Field: resourcepreset.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[resourcepreset.OrderField]{Field: resourcepreset.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

func resourcePresetBaseFilter(f gen.ResourcePresetFilter) resourcepreset.Filter {
	return resourcepreset.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name),
		ResourceGroupID: uuidFilter(f.ResourceGroupID), CreatedAt: timeFilter(f.CreatedAt),
	}
}

func resourcePresetAdminFilter(f gen.AdminResourcePresetFilter) resourcepreset.Filter {
	out := resourcePresetBaseFilter(gen.ResourcePresetFilter{
		EntityID: f.EntityID, Name: f.Name, ResourceGroupID: f.ResourceGroupID, CreatedAt: f.CreatedAt,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.And, out.Or, out.Not = nestedAdminPresetFilters(f.And), nestedAdminPresetFilters(f.Or), nestedAdminPresetFilters(f.Not)
	return out
}

func nestedAdminPresetFilters(list []*gen.AdminResourcePresetFilter) []resourcepreset.Filter {
	if list == nil {
		return nil
	}
	out := make([]resourcepreset.Filter, len(list))
	for i, f := range list {
		out[i] = resourcePresetAdminFilter(*f)
	}
	return out
}

func resourcePresetScopedFilter(f gen.ScopedResourcePresetFilter) resourcepreset.Filter {
	out := resourcePresetBaseFilter(gen.ResourcePresetFilter{
		EntityID: f.EntityID, Name: f.Name, ResourceGroupID: f.ResourceGroupID, CreatedAt: f.CreatedAt,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.And, out.Or, out.Not = nestedScopedPresetFilters(f.And), nestedScopedPresetFilters(f.Or), nestedScopedPresetFilters(f.Not)
	return out
}

func nestedScopedPresetFilters(list []*gen.ScopedResourcePresetFilter) []resourcepreset.Filter {
	if list == nil {
		return nil
	}
	out := make([]resourcepreset.Filter, len(list))
	for i, f := range list {
		out[i] = resourcePresetScopedFilter(*f)
	}
	return out
}

func resourcePresetGroups(g *gen.ResourcePresetGroupBy) ([]query.Group[resourcepreset.GroupField], bool) {
	if g == nil || g.ResourceGroupID == nil {
		return nil, false
	}
	withoutNull := g.ResourceGroupID.IncludeNull != nil && !*g.ResourceGroupID.IncludeNull
	return []query.Group[resourcepreset.GroupField]{{Field: resourcepreset.GroupResourceGroup}}, withoutNull
}

func resourcePresetAggregateOrders(keys []*gen.ResourcePresetAggregateOrderBy) []query.Order[resourcepreset.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[resourcepreset.AggregatePart], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.ResourceGroupID != nil:
			out = append(out, query.Order[resourcepreset.AggregatePart]{Field: resourcepreset.PartResourceGroup, Direction: orderDirection(*k.ResourceGroupID)})
		case k.Count != nil:
			out = append(out, query.Order[resourcepreset.AggregatePart]{Field: resourcepreset.PartCount, Direction: orderDirection(*k.Count)})
		}
	}
	return out
}

func resourcePresetAggregate(groups []query.Group[resourcepreset.GroupField], res query.AggregateResult) *gen.ResourcePresetAggregate {
	out := &gen.ResourcePresetAggregate{
		Total:  &gen.ResourcePresetAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.ResourcePresetAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		key := &gen.ResourcePresetGroupKey{}
		for i, f := range groups {
			if f.Field == resourcepreset.GroupResourceGroup {
				key.ResourceGroupID = g.Keys[i].UUID
			}
		}
		out.Groups = append(out.Groups, &gen.ResourcePresetAggregateGroup{Key: key, Count: g.Values.Count})
	}
	return out
}

// resourcePresetNodes is the batch function of the ResourcePreset loader: it reads the presets
// of keys in one bulk get and answers one node per key, in the order of keys. One that is
// missing or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) resourcePresetNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ResourcePresetID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, resourcePresetID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.ResourcePresets.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.ResourcePreset, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = resourcePresetNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// resourcePresetPageOf returns the page of the presets under the resource group, from one
// list of the group. The list of a group the acting user may not read is empty.
func (r *Resolver) resourcePresetPageOf(ctx context.Context, group uuid.UUID, filter *gen.ResourcePresetFilter, orderBy []*gen.ResourcePresetOrderBy, limit, offset *int) (*gen.ResourcePresetPage, error) {
	in, err := resourcePresetSearchInput(ctx, limit, offset, orderBy)
	if err != nil {
		return nil, err
	}
	if filter != nil {
		in.Filter = resourcePresetBaseFilter(*filter)
	}
	lists, err := r.ResourcePresets.ListUnderGroups(ctx, resourcepreset.GroupListInput{Groups: []entity.ResourceGroupID{resourceGroupID(group)}, SearchInput: in})
	if err != nil {
		return nil, err
	}
	if len(lists) == 0 {
		return resourcePresetPage(query.Result[resourcepreset.ResourcePreset]{}), nil
	}
	return resourcePresetPage(lists[0].Page), nil
}

// resourcePresetSearchInput returns the page, the order and the skip of a preset search.
func resourcePresetSearchInput(ctx context.Context, limit, offset *int, orderBy []*gen.ResourcePresetOrderBy) (resourcepreset.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return resourcepreset.SearchInput{}, err
	}
	in := resourcepreset.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if orderBy != nil {
		in.Order = resourcePresetOrders(orderBy)
	}
	return in, nil
}
