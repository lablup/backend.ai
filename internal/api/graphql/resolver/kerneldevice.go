package resolver

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// kernelDeviceTypeName is the GraphQL type name of a device a kernel got.
const kernelDeviceTypeName = "KernelDevice"

// kernelDeviceLoader reads the devices of kernels by kernel id. Nil is a kernel whose devices are
// unknown.
type kernelDeviceLoader = dataloadgen.Loader[uuid.UUID, []*gen.KernelDevice]

func (r *Resolver) kernelDeviceBatch(ctx context.Context, ids []uuid.UUID) ([][]*gen.KernelDevice, []error) {
	out := make([][]*gen.KernelDevice, len(ids))
	ops, err := r.sessions()
	if err != nil {
		return nil, []error{err}
	}
	want := make([]entity.KernelID, len(ids))
	for i, id := range ids {
		want[i] = entity.NewFieldID[entity.KernelKind](id)
	}
	res, err := ops.KernelDevicesOf(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID][]*gen.KernelDevice, len(res.Successes))
	for _, l := range res.Successes {
		if l.Devices == nil {
			continue
		}
		nodes := make([]*gen.KernelDevice, len(l.Devices))
		for i, d := range l.Devices {
			nodes[i] = kernelDeviceNode(d)
		}
		found[l.KernelID.UUID()] = nodes
	}
	failed := make(map[uuid.UUID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID.UUID()] = f.Err
	}
	errs := make([]error, len(ids))
	for i, id := range ids {
		out[i], errs[i] = found[id], failed[id]
	}
	return out, errs
}

// kernelDeviceNodes reads the devices of the keys in one call. A device that is missing or
// unreadable is a nil node and no error.
func (r *Resolver) kernelDeviceNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	ops, err := r.sessions()
	if err != nil {
		return nil, []error{err}
	}
	var want []session.ReceivedDeviceID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, entity.NewFieldID[session.ReceivedDeviceKind](k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := ops.BulkGetKernelDevices(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.KernelDevice, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = kernelDeviceNode(v)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

func kernelDeviceNode(v session.ReceivedDevice) *gen.KernelDevice {
	out := &gen.KernelDevice{
		ID: compat.EncodeRelayID(kernelDeviceTypeName, v.ID.UUID()), FieldID: v.ID.UUID(), KernelID: v.KernelID.UUID(),
		Memory: scalar.Decimal(v.Memory),
	}
	if v.DeviceModelID != nil {
		id := v.DeviceModelID.UUID()
		out.DeviceModelID = &id
	}
	if n := v.Node; n != nil {
		id := n.AgentDeviceID
		out.AgentDeviceID, out.DeviceUUID, out.Driver, out.Pool, out.DeviceName = &id, n.DeviceUUID, &n.Driver, &n.Pool, &n.DeviceName
		out.Attributes = json.RawMessage(n.Attributes)
	}
	return out
}
