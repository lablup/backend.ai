package resourcegroup

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
)

// SessionType is a session type a resource group takes, as the database stores it.
type SessionType string

// The session types a resource group takes.
const (
	SessionInteractive SessionType = "interactive"
	SessionBatch       SessionType = "batch"
	SessionInference   SessionType = "inference"
)

// ResourceGroup is a resource group as the layers exchange it.
type ResourceGroup struct {
	ID             entity.ResourceGroupID
	Name           string
	Description    *string
	IsActive       bool
	IsPublic       bool
	IsDefault      bool
	UseHostNetwork bool
	// NetworkDriver is the default network driver of the group. nil creates no network.
	NetworkDriver       *string
	SchedulingProfileID entity.SchedulingProfileID
	SessionProfileID    *entity.SessionProfileID
	AllowedSessionTypes []SessionType
	// ExecutionEnvironmentID is the cluster of the group. nil is none.
	ExecutionEnvironmentID *entity.ExecutionEnvironmentID
	// NodeLabelValues are the node label values of the cluster the group selects, in order.
	// Empty, not nil, is none.
	NodeLabelValues []string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Slot is the quantity of one resource slot. Quantity is a decimal in the text form of
// PostgreSQL numeric.
type Slot struct {
	Name     string
	Quantity string
}

// Info is the resources of a resource group, computed on read from its agents.
type Info struct {
	// ID is the resource group the resources belong to.
	ID entity.ResourceGroupID
	// Capacity is the sum of the agents that are alive and schedulable and have no node label
	// value the group does not select.
	Capacity []Slot
	// Used is the sum of the resources used on the same agents.
	Used []Slot
	// Free is Capacity minus Used.
	Free []Slot
	// MaxPerNode is the largest capacity minus used one of the same agents has, for each slot.
	MaxPerNode []Slot
	// Devices is the GPU devices of the same agents per device model and memory.
	Devices []DeviceCount
}

// DeviceCount is the GPU devices of one device model and memory in a resource group.
type DeviceCount struct {
	// DeviceModelID is nil for the devices with no model name.
	DeviceModelID *devicemodel.DeviceModelID
	// Memory is the memory of one device in bytes, as decimal text.
	Memory string
	// Total counts the devices that are not gone.
	Total int32
	// Free counts the devices that can be placed on now.
	Free int32
}

// Type is the entity type of a resource group.
func Type() entity.Type { return entity.ResourceGroupKind{}.Type() }
