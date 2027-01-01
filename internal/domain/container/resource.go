package container

import "github.com/lablup/backend.ai/internal/domain/entity"

// Resource is a quantity of one resource slot, by the name of the slot type.
type Resource struct {
	SlotTypeID entity.ResourceSlotTypeID
	SlotName   string
	Quantity   string
}

// DeviceModelName is the model name a driver reports for its devices.
type DeviceModelName struct {
	Driver string
	Name   string
}

// Allocation is the devices the runtime gave a container.
type Allocation struct {
	Devices []AllocatedDevice
}

// AllocatedDevice is a GPU a container got, named by its location.
type AllocatedDevice struct {
	Driver string
	Pool   string
	Name   string
	// SharedMemory is the bytes of a memory share; nil is the memory of the device.
	SharedMemory *int64
}
