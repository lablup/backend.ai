package kernelgroup

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Type is the entity type of a kernel group.
func Type() entity.Type { return entity.KernelGroupKind{}.FieldType() }

// Environ is one environment variable of a kernel group.
type Environ struct {
	ID            uuid.UUID
	KernelGroupID entity.KernelGroupID
	Key           string
	Value         string
}

// ResourceSlot is one requested resource slot of a kernel group. Quantity is a decimal text.
type ResourceSlot struct {
	ID            uuid.UUID
	KernelGroupID entity.KernelGroupID
	SlotName      string
	Quantity      string
}

// VFolderMount is one virtual folder a kernel group mounts. Permission is the stored value
// (`ro` or `rw`).
type VFolderMount struct {
	ID               uuid.UUID
	KernelGroupID    entity.KernelGroupID
	VFolderID        entity.VFolderID
	Subpath          string
	MountDestination string
	Permission       string
}

// The permissions of a mount, as the database stores them.
const (
	PermissionReadOnly  = "ro"
	PermissionReadWrite = "rw"
)

// EnvironFilter is the filter of the environment variables of a kernel group.
type EnvironFilter struct {
	ID  *query.UUIDFilter
	Key *query.StringFilter
}

// EnvironOrderField is a field the environment variables are sorted by.
type EnvironOrderField int

// The order fields of the environment variables.
const (
	EnvironOrderKey EnvironOrderField = iota
)

// EnvironSearchInput is the input of the search of the environment variables.
type EnvironSearchInput struct {
	Filter EnvironFilter
	Order  []query.Order[EnvironOrderField]
	Page   query.Page
	Skip   query.Skip
}

// ResourceSlotFilter is the filter of the resource slots of a kernel group.
type ResourceSlotFilter struct {
	ID       *query.UUIDFilter
	SlotName *query.StringFilter
	Quantity *query.DecimalFilter
}

// ResourceSlotOrderField is a field the resource slots are sorted by.
type ResourceSlotOrderField int

// The order fields of the resource slots.
const (
	ResourceSlotOrderSlotName ResourceSlotOrderField = iota
	ResourceSlotOrderQuantity
)

// ResourceSlotSearchInput is the input of the search of the resource slots.
type ResourceSlotSearchInput struct {
	Filter ResourceSlotFilter
	Order  []query.Order[ResourceSlotOrderField]
	Page   query.Page
	Skip   query.Skip
}

// VFolderMountFilter is the filter of the virtual folder mounts of a kernel group.
type VFolderMountFilter struct {
	VFolderID        *query.UUIDFilter
	MountDestination *query.StringFilter
}

// VFolderMountSearchInput is the input of the search of the virtual folder mounts. The order
// is the mount destination.
type VFolderMountSearchInput struct {
	Filter VFolderMountFilter
	Page   query.Page
	Skip   query.Skip
}

// SearchOperation is the read of the rows under a kernel group: the READ of the session of the
// kernel group. The entity type is the session, so the gate decides on the owner.
func SearchOperation(action string) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.SessionKind{}.Type(), Permission: rbac.PermissionRead, ActionName: action, CodeOperation: errcode.Search,
	}}
}

// The action names of the searches.
const (
	ActionSearchEnvirons      = "search_kernel_group_environ"
	ActionSearchResourceSlots = "search_kernel_group_resource_slots"
	ActionSearchVFolderMounts = "search_kernel_group_vfolder_mounts"
)
