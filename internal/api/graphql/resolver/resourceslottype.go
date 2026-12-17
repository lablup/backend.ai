package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/resourceslottypeapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
)

// resourceSlotTypeTypeName is the GraphQL type name of a resource slot type, the type name of
// its Relay id.
const resourceSlotTypeTypeName = "ResourceSlotType"

// resourceSlotTypeResolvers is the part of the Resolver the ResourceSlotType resolvers read: its
// Ops field and, in addNodeLoaders, its node loader.
type resourceSlotTypeResolvers struct {
	// ResourceSlotTypes runs the operations of the resource slot type.
	ResourceSlotTypes resourceslottypeapi.Ops
}

// UseResourceSlotTypes sets the operations of the resource slot type.
func (r *Resolver) UseResourceSlotTypes(ops resourceslottypeapi.Ops) { r.ResourceSlotTypes = ops }

func (*resourceSlotTypeResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[resourceSlotTypeTypeName] = dataloadgen.NewLoader(r.resourceSlotTypeNodes, opts...)
}

func resourceSlotTypeID(id uuid.UUID) entity.ResourceSlotTypeID {
	return entity.NewID[entity.ResourceSlotTypeKind](id)
}

func resourceSlotTypeIDs(ids []uuid.UUID) []entity.ResourceSlotTypeID {
	out := make([]entity.ResourceSlotTypeID, len(ids))
	for i, id := range ids {
		out[i] = resourceSlotTypeID(id)
	}
	return out
}

// resourceSlotTypeNodes reads the resource slot types of the keys in one call.
func (r *Resolver) resourceSlotTypeNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ResourceSlotTypeID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, resourceSlotTypeID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.ResourceSlotTypes.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.ResourceSlotType, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = resourceSlotTypeNode(v)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

func resourceSlotTypeNode(v resourceslottype.ResourceSlotType) *gen.ResourceSlotType {
	return &gen.ResourceSlotType{
		ID:                      compat.EncodeID(resourceSlotTypeTypeName, v.ID),
		EntityID:                v.ID.UUID(),
		SlotName:                v.SlotName,
		SlotType:                gen.ResourceSlotKind(strings.ToUpper(string(v.SlotType))),
		Required:                v.Required,
		Enabled:                 v.Enabled,
		DisplayName:             v.DisplayName,
		Description:             v.Description,
		DisplayUnit:             v.DisplayUnit,
		DisplayIcon:             v.DisplayIcon,
		NumberFormatBinary:      v.NumberFormatBinary,
		NumberFormatRoundLength: int(v.NumberFormatRoundLength),
		Rank:                    int(v.Rank),
		CreatedAt:               v.CreatedAt,
		UpdatedAt:               v.UpdatedAt,
	}
}

func resourceSlotTypePage(res query.Result[resourceslottype.ResourceSlotType]) *gen.ResourceSlotTypePage {
	items := make([]*gen.ResourceSlotType, len(res.Items))
	for i, v := range res.Items {
		items[i] = resourceSlotTypeNode(v)
	}
	return &gen.ResourceSlotTypePage{Items: items, TotalCount: res.Total}
}

func resourceSlotTypePayload(res query.Partial[entity.ResourceSlotTypeID, resourceslottype.ResourceSlotType]) *gen.PartialBulkResourceSlotTypePayload {
	out := &gen.PartialBulkResourceSlotTypePayload{
		Successes: make([]*gen.ResourceSlotType, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for i, v := range res.Successes {
		out.Successes[i] = resourceSlotTypeNode(v)
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: resourceslottypeapi.FailureMessage(f.Err)})
	}
	return out
}

func resourceSlotTypeCreateInput(in gen.CreateResourceSlotTypeInput) resourceslottype.CreateInput {
	return resourceslottype.CreateInput{
		SlotName: in.SlotName, SlotType: resourceslottype.Kind(strings.ToLower(string(in.SlotType))),
		Required: in.Required, Enabled: in.Enabled,
		DisplayName: in.DisplayName, Description: in.Description, DisplayUnit: in.DisplayUnit, DisplayIcon: in.DisplayIcon,
		NumberFormatBinary: in.NumberFormatBinary, NumberFormatRoundLength: in.NumberFormatRoundLength, Rank: in.Rank,
	}
}

func resourceSlotTypeUpdateInput(in gen.UpdateResourceSlotTypeInput) resourceslottype.UpdateInput {
	return resourceslottype.UpdateInput{
		Required: in.Required, Enabled: in.Enabled,
		DisplayName: in.DisplayName, Description: in.Description, DisplayUnit: in.DisplayUnit, DisplayIcon: in.DisplayIcon,
		NumberFormatBinary: in.NumberFormatBinary, NumberFormatRoundLength: in.NumberFormatRoundLength, Rank: in.Rank,
	}
}

func resourceSlotTypeOrders(keys []*gen.ResourceSlotTypeOrderBy) []query.Order[resourceslottype.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[resourceslottype.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[resourceslottype.OrderField]{Field: resourceslottype.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.SlotName != nil:
			out = append(out, query.Order[resourceslottype.OrderField]{Field: resourceslottype.OrderSlotName, Direction: orderDirection(*k.SlotName)})
		case k.Rank != nil:
			out = append(out, query.Order[resourceslottype.OrderField]{Field: resourceslottype.OrderRank, Direction: orderDirection(*k.Rank)})
		}
	}
	return out
}

func resourceSlotTypeGroups(g *gen.ResourceSlotTypeGroupBy) ([]query.Group[resourceslottype.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[resourceslottype.GroupField]
	if g.SlotType != nil {
		if g.SlotType.IncludeEmpty != nil && *g.SlotType.IncludeEmpty {
			return nil, resourceslottypeapi.InvalidFilter(resourceslottypeapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[resourceslottype.GroupField]{Field: resourceslottype.GroupSlotType})
	}
	if g.Enabled != nil {
		out = append(out, query.Group[resourceslottype.GroupField]{Field: resourceslottype.GroupEnabled})
	}
	return out, nil
}

func resourceSlotTypeAggregateOrders(keys []*gen.ResourceSlotTypeAggregateOrderBy) []query.Order[resourceslottype.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[resourceslottype.AggregatePart], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.SlotType != nil:
			out = append(out, query.Order[resourceslottype.AggregatePart]{Field: resourceslottype.PartSlotType, Direction: orderDirection(*k.SlotType)})
		case k.Enabled != nil:
			out = append(out, query.Order[resourceslottype.AggregatePart]{Field: resourceslottype.PartEnabled, Direction: orderDirection(*k.Enabled)})
		case k.Count != nil:
			out = append(out, query.Order[resourceslottype.AggregatePart]{Field: resourceslottype.PartCount, Direction: orderDirection(*k.Count)})
		}
	}
	return out
}

func resourceSlotTypeAggregate(groups []query.Group[resourceslottype.GroupField], res query.AggregateResult) *gen.ResourceSlotTypeAggregate {
	out := &gen.ResourceSlotTypeAggregate{
		Total:  &gen.ResourceSlotTypeAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.ResourceSlotTypeAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		key := &gen.ResourceSlotTypeGroupKey{}
		for i, f := range groups {
			switch f.Field {
			case resourceslottype.GroupSlotType:
				if g.Keys[i].Text != nil {
					kind := gen.ResourceSlotKind(strings.ToUpper(*g.Keys[i].Text))
					key.SlotType = &kind
				}
			case resourceslottype.GroupEnabled:
				key.Enabled = g.Keys[i].Bool
			}
		}
		out.Groups = append(out.Groups, &gen.ResourceSlotTypeAggregateGroup{Key: key, Count: g.Values.Count})
	}
	return out
}

func resourceSlotTypeFilter(f gen.AdminResourceSlotTypeFilter) resourceslottype.Filter {
	out := resourceSlotTypeBaseFilter(gen.ResourceSlotTypeFilter{
		EntityID: f.EntityID, SlotName: f.SlotName, SlotType: f.SlotType, DisplayName: f.DisplayName,
		Enabled: f.Enabled, Required: f.Required,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.And = nestedResourceSlotTypeFilters(f.And)
	out.Or = nestedResourceSlotTypeFilters(f.Or)
	out.Not = nestedResourceSlotTypeFilters(f.Not)
	return out
}

func nestedResourceSlotTypeFilters(list []*gen.AdminResourceSlotTypeFilter) []resourceslottype.Filter {
	if list == nil {
		return nil
	}
	out := make([]resourceslottype.Filter, len(list))
	for i, f := range list {
		out[i] = resourceSlotTypeFilter(*f)
	}
	return out
}

func resourceSlotTypeBaseFilter(f gen.ResourceSlotTypeFilter) resourceslottype.Filter {
	out := resourceslottype.Filter{
		EntityID: uuidFilter(f.EntityID), SlotName: stringFilter(f.SlotName), DisplayName: stringFilter(f.DisplayName),
		Enabled: f.Enabled, Required: f.Required,
	}
	if k := f.SlotType; k != nil {
		out.SlotType = enumFilter[gen.ResourceSlotKind, resourceslottype.Kind](k.Equals, k.NotEquals, k.In, k.NotIn)
	}
	return out
}
