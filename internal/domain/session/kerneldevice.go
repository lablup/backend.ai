package session

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ReceivedDeviceKind is the field kind of a device a kernel got.
type ReceivedDeviceKind struct{}

// FieldType is the entity type name of a device a kernel got.
func (ReceivedDeviceKind) FieldType() entity.Type { return "kernel_device" }

// ReceivedDeviceID is the identifier of a row of a device a kernel got.
type ReceivedDeviceID = entity.FieldID[ReceivedDeviceKind]

// ReceivedDevice is one GPU a kernel got.
type ReceivedDevice struct {
	ID       ReceivedDeviceID
	KernelID entity.KernelID
	// DeviceModelID is nil for a device whose driver reports no model name.
	DeviceModelID *devicemodel.DeviceModelID
	// Memory is the memory in bytes the kernel got of the device, a decimal text.
	Memory string
	// Node is the device of the node, nil when the caller may not read its agent.
	Node *ReceivedDeviceNode
}

// ReceivedDeviceNode is the identity and the location of a received device, which hold the name
// of the node.
type ReceivedDeviceNode struct {
	AgentDeviceID uuid.UUID
	// DeviceUUID is nil for a device its driver gives no UUID.
	DeviceUUID *string
	Driver     string
	Pool       string
	DeviceName string
	// Attributes is the JSON object of the attributes the driver publishes.
	Attributes []byte
}

// KernelDeviceList is the GPUs one kernel got.
type KernelDeviceList struct {
	KernelID entity.KernelID
	// Devices is nil when the devices of the kernel are unknown (KernelDeviceRecord) and
	// empty when it got none.
	Devices []ReceivedDevice
}

// ListKernelDevicesOperation is the read of the GPUs of kernels: the READ of the session of
// each kernel.
func ListKernelDevicesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_kernel_devices", errcode.Read)}
}

// BulkGetReceivedDevicesOperation is the partial bulk get of the GPUs kernels got by their own
// id, under the READ of the session.
func BulkGetReceivedDevicesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_kernel_devices", errcode.Read)}
}
