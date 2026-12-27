package resolver

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// agentDeviceTypeName is the GraphQL type name of a device of a node.
const agentDeviceTypeName = "AgentDevice"

// agentDeviceSearchInput reads the filter, the page and the part of the answer the caller reads.
func agentDeviceSearchInput(ctx context.Context, filter *gen.AgentDeviceFilter, limit, offset *int) (agent.NodeDeviceSearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return agent.NodeDeviceSearchInput{}, err
	}
	in := agent.NodeDeviceSearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = agent.NodeDeviceFilter{
			FieldID: uuidFilter(filter.FieldID), DeviceModelID: uuidFilter(filter.DeviceModelID),
			DeviceUUID: stringFilter(filter.DeviceUUID), Gone: filter.Gone,
		}
	}
	return in, nil
}

// agentDeviceNodes reads the devices of nodes of the keys in one call, under the READ of their
// agents. A device that is missing or unreadable is a nil node and no error.
func (r *Resolver) agentDeviceNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []agent.NodeDeviceID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, entity.NewFieldID[agent.NodeDeviceKind](k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.Agents.BulkGetDevices(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.AgentDevice, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = agentDeviceNode(v)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

func agentDeviceNode(v agent.NodeDevice) *gen.AgentDevice {
	out := &gen.AgentDevice{
		ID: compat.EncodeRelayID(agentDeviceTypeName, v.ID.UUID()), FieldID: v.ID.UUID(), AgentID: v.AgentID.UUID(),
		DeviceUUID: v.DeviceUUID, Driver: v.Driver, Pool: v.Pool, DeviceName: v.DeviceName, Memory: scalar.Decimal(v.Memory),
		Shareable: v.Shareable, Attributes: json.RawMessage(v.Attributes), GoneAt: v.GoneAt,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.DeviceModelID != nil {
		id := v.DeviceModelID.UUID()
		out.DeviceModelID = &id
	}
	return out
}

func agentDevicePage(res query.Result[agent.NodeDevice]) *gen.AgentDevicePage {
	out := &gen.AgentDevicePage{Items: make([]*gen.AgentDevice, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, agentDeviceNode(v))
	}
	return out
}
