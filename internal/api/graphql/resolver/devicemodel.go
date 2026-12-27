package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/devicemodelapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// deviceModelTypeName is the GraphQL type name of a device model, the type name of its Relay id.
const deviceModelTypeName = "DeviceModel"

// deviceModelResolvers is the part of the Resolver the DeviceModel resolvers read: its Ops field
// and, in addNodeLoaders, its node loader.
type deviceModelResolvers struct {
	// DeviceModels runs the operations of the device model.
	DeviceModels devicemodelapi.Ops
}

// UseDeviceModels sets the operations of the device model.
func (r *Resolver) UseDeviceModels(ops devicemodelapi.Ops) { r.DeviceModels = ops }

func (*deviceModelResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[deviceModelTypeName] = dataloadgen.NewLoader(r.deviceModelNodes, opts...)
}

func deviceModelID(id uuid.UUID) devicemodelentity.DeviceModelID {
	return entity.NewID[devicemodelentity.Kind](id)
}

// deviceModelNodes reads the device models of the keys in one call.
func (r *Resolver) deviceModelNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []devicemodelentity.DeviceModelID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, deviceModelID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.DeviceModels.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.DeviceModel, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = deviceModelNode(v)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

func deviceModelNode(v devicemodel.DeviceModel) *gen.DeviceModel {
	return &gen.DeviceModel{
		ID:          compat.EncodeID(deviceModelTypeName, v.ID),
		EntityID:    v.ID.UUID(),
		Vendor:      v.Vendor,
		DisplayName: v.DisplayName,
		Generation:  v.Generation,
		Memory:      scalar.Decimal(v.Memory),
		CreatedAt:   v.CreatedAt,
		UpdatedAt:   v.UpdatedAt,
	}
}

func deviceModelPage(res query.Result[devicemodel.DeviceModel]) *gen.DeviceModelPage {
	items := make([]*gen.DeviceModel, len(res.Items))
	for i, v := range res.Items {
		items[i] = deviceModelNode(v)
	}
	return &gen.DeviceModelPage{Items: items, TotalCount: res.Total}
}

func deviceModelOrders(keys []*gen.DeviceModelOrderBy) []query.Order[devicemodel.OrderField] {
	out := make([]query.Order[devicemodel.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[devicemodel.OrderField]{Field: devicemodel.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.DisplayName != nil:
			out = append(out, query.Order[devicemodel.OrderField]{Field: devicemodel.OrderDisplayName, Direction: orderDirection(*k.DisplayName)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[devicemodel.OrderField]{Field: devicemodel.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		}
	}
	return out
}

func deviceModelFilter(f gen.AdminDeviceModelFilter) devicemodel.Filter {
	out := deviceModelBaseFilter(gen.DeviceModelFilter{
		EntityID: f.EntityID, DisplayName: f.DisplayName, Vendor: f.Vendor, Generation: f.Generation,
	})
	out.And = nestedDeviceModelFilters(f.And)
	out.Or = nestedDeviceModelFilters(f.Or)
	out.Not = nestedDeviceModelFilters(f.Not)
	return out
}

func nestedDeviceModelFilters(list []*gen.AdminDeviceModelFilter) []devicemodel.Filter {
	if list == nil {
		return nil
	}
	out := make([]devicemodel.Filter, len(list))
	for i, f := range list {
		out[i] = deviceModelFilter(*f)
	}
	return out
}

func deviceModelBaseFilter(f gen.DeviceModelFilter) devicemodel.Filter {
	return devicemodel.Filter{
		EntityID: uuidFilter(f.EntityID), DisplayName: stringFilter(f.DisplayName),
		Vendor: stringFilter(f.Vendor), Generation: stringFilter(f.Generation),
	}
}

func deviceModelUpdateInput(in gen.UpdateDeviceModelInput) devicemodel.UpdateInput {
	out := devicemodel.UpdateInput{DisplayName: in.DisplayName}
	if v, ok := in.Vendor.ValueOK(); ok {
		if v == nil {
			out.Vendor = patch.Null[string]()
		} else {
			out.Vendor = patch.Set(*v)
		}
	}
	if v, ok := in.Generation.ValueOK(); ok {
		if v == nil {
			out.Generation = patch.Null[string]()
		} else {
			out.Generation = patch.Set(*v)
		}
	}
	return out
}

func deviceModelPayload(res query.Partial[devicemodelentity.DeviceModelID, devicemodel.DeviceModel]) *gen.PartialBulkDeviceModelPayload {
	out := &gen.PartialBulkDeviceModelPayload{
		Successes: make([]*gen.DeviceModel, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for i, v := range res.Successes {
		out.Successes[i] = deviceModelNode(v)
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: devicemodelapi.FailureMessage(f.Err)})
	}
	return out
}
