package kernelgroupstore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/kernelgroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// EnvironSpecOf exposes the search Spec and the order map of the environment variables to the
// tests, without the order by key: the table has the unique index `(kernel_group_id, key)`,
// which serves the order inside one kernel group only. Remove the exclusion when a migration
// adds the index `kernel_group_environ(key, id)`.
func EnvironSpecOf(s *Store) (*search.Spec, search.OrderMap[kernelgroup.EnvironOrderField]) {
	m := maps.Clone(s.environOrders)
	delete(m, kernelgroup.EnvironOrderKey)
	return s.environSpec, m
}

// SlotSpecOf exposes the search Spec and the order map of the resource slots to the tests,
// without the orders by slot name and quantity: the table has no index for them and the
// search always runs inside one kernel group. Remove the exclusions when a migration adds the
// indexes `kernel_group_resource_slots(quantity, id)` and a slot name index.
func SlotSpecOf(s *Store) (*search.Spec, search.OrderMap[kernelgroup.ResourceSlotOrderField]) {
	m := maps.Clone(s.slotOrders)
	delete(m, kernelgroup.ResourceSlotOrderSlotName)
	delete(m, kernelgroup.ResourceSlotOrderQuantity)
	return s.slotSpec, m
}

// MountSpecOf exposes the search Spec and the order map of the vfolder mounts to the tests,
// without the order by mount destination: the table has the unique index
// `(kernel_group_id, mount_destination)`, which serves the order inside one kernel group only.
// Remove the exclusion when a migration adds the index
// `kernel_group_vfolder_mounts(mount_destination, id)`.
func MountSpecOf(s *Store) (*search.Spec, search.OrderMap[mountOrderField]) {
	m := maps.Clone(s.mountOrders)
	delete(m, mountOrderDestination)
	return s.mountSpec, m
}
