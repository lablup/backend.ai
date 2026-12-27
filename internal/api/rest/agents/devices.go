package agentsrest

import (
	"context"
	"encoding/json"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/agents/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/agent"
)

// SearchDevicesOfAgent reads one page of the devices of the node of an agent, under the READ of
// the agent.
func (h *Handler) SearchDevicesOfAgent(ctx context.Context, req gen.SearchDevicesOfAgentRequestObject) (gen.SearchDevicesOfAgentResponseObject, error) {
	var in agent.NodeDeviceSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if f := b.Filter; f != nil {
			in.Filter = agent.NodeDeviceFilter{
				FieldID:       restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
				DeviceModelID: restfilter.UUID((*restfilter.UUIDInput)(f.DeviceModelId)),
				DeviceUUID:    restfilter.String((*restfilter.StringInput)(f.DeviceUuid)),
				Gone:          f.Gone,
			}
		}
	}
	res, err := h.ops.SearchDevices(ctx, agentID(req.AgentId), in)
	if err != nil {
		return nil, err
	}
	out := gen.AgentDevicePage{Items: make([]gen.AgentDevice, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, deviceResponse(v))
	}
	return gen.SearchDevicesOfAgent200JSONResponse(out), nil
}

func deviceResponse(v agent.NodeDevice) gen.AgentDevice {
	out := gen.AgentDevice{
		Id: v.ID.UUID(), AgentId: v.AgentID.UUID(), DeviceUuid: v.DeviceUUID, Driver: v.Driver, Pool: v.Pool,
		DeviceName: v.DeviceName, Memory: v.Memory, Shareable: v.Shareable, Attributes: json.RawMessage(v.Attributes),
		GoneAt: v.GoneAt, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.DeviceModelID != nil {
		id := v.DeviceModelID.UUID()
		out.DeviceModelId = &id
	}
	return out
}
