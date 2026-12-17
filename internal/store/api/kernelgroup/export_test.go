package kernelgroupstore

import (
	"github.com/lablup/backend.ai/internal/domain/kernelgroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// EnvironSpecOf exposes the search Spec and the order map of the environment variables to the tests.
func EnvironSpecOf(s *Store) (*search.Spec, search.OrderMap[kernelgroup.EnvironOrderField]) {
	return s.environSpec, s.environOrders
}

// SlotSpecOf exposes the search Spec and the order map of the resource slots to the tests.
func SlotSpecOf(s *Store) (*search.Spec, search.OrderMap[kernelgroup.ResourceSlotOrderField]) {
	return s.slotSpec, s.slotOrders
}

// MountSpecOf exposes the search Spec and the order map of the vfolder mounts to the tests.
func MountSpecOf(s *Store) (*search.Spec, search.OrderMap[mountOrderField]) {
	return s.mountSpec, s.mountOrders
}
