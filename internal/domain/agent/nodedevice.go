package agent

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// NodeDeviceKind is the field kind of a device of the node of an agent.
type NodeDeviceKind struct{}

// FieldType is the entity type name of a device of a node.
func (NodeDeviceKind) FieldType() entity.Type { return "agent_device" }

// NodeDeviceID is the identifier of a row of a device of a node.
type NodeDeviceID = entity.FieldID[NodeDeviceKind]

// NodeDeviceType is the entity type of a device of a node.
func NodeDeviceType() entity.Type { return NodeDeviceKind{}.FieldType() }

// NodeDevice is one device of the node of an agent, as the reports left it.
type NodeDevice struct {
	ID      NodeDeviceID
	AgentID entity.AgentID
	// DeviceModelID is nil for a device whose driver reports no model name.
	DeviceModelID *devicemodel.DeviceModelID
	// DeviceUUID is nil for a device its driver gives no UUID.
	DeviceUUID *string
	// Driver, Pool and DeviceName are the location of the device.
	Driver     string
	Pool       string
	DeviceName string
	// Memory is the memory of the device in bytes, a decimal text.
	Memory    string
	Shareable bool
	// Attributes is the JSON object of the attributes the driver publishes.
	Attributes []byte
	// GoneAt is when the reports stopped listing the device, nil while they list it.
	GoneAt    *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NodeDeviceFilter is the filter of the devices of a node. The conditions that are set apply
// together. Gone selects the gone devices (true) or the others (false).
type NodeDeviceFilter struct {
	FieldID       *query.UUIDFilter
	DeviceModelID *query.UUIDFilter
	DeviceUUID    *query.StringFilter
	Gone          *bool
}

// NodeDeviceSearchInput is the input of the search of the devices of a node. The order is fixed.
type NodeDeviceSearchInput struct {
	Filter NodeDeviceFilter
	Page   query.Page
	Skip   query.Skip
}

// ListDeviceSessionsOperation is the list of the sessions that used a device of a node: the READ
// of the agent.
func ListDeviceSessionsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_agent_device_sessions", errcode.Search)}
}

// SearchNodeDevicesOperation is the search of the devices of a node: the READ of the agent.
func SearchNodeDevicesOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "search_agent_devices", errcode.Search)}
}
