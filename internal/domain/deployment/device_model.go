package deployment

import (
	"math/big"
	"slices"

	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// The GPU slots, the names of those of domain/session, which this package may not import.
const (
	slotCudaMem    = "cuda.mem"
	slotCudaShares = "cuda.shares"
	slotCudaDevice = "cuda.device"
)

// CheckDeviceModelRequest refuses a revision that names a device model and requests no GPU.
// slots are those of the revision after its preset filled them.
func CheckDeviceModelRequest(op errcode.Operation, model *devicemodelentity.DeviceModelID, slots []SlotQuantity) error {
	gpu := func(s SlotQuantity) bool {
		if s.SlotName != slotCudaMem && s.SlotName != slotCudaShares && s.SlotName != slotCudaDevice {
			return false
		}
		q, ok := new(big.Rat).SetString(s.Quantity)
		return ok && q.Sign() > 0
	}
	if model != nil && !slices.ContainsFunc(slots, gpu) {
		return invalid(op, "the revision names a device model and requests no GPU")
	}
	return nil
}

// CheckDeviceModelExists refuses a device model that does not exist.
func CheckDeviceModelExists(op errcode.Operation, exists bool) error {
	if !exists {
		return invalid(op, "the device model does not exist")
	}
	return nil
}

// CheckDeviceModelInResourceGroup refuses a target revision of a device model that no device of
// the resource group has.
func CheckDeviceModelInResourceGroup(op errcode.Operation, found bool) error {
	if !found {
		return invalid(op, "the device model is not of a device of the resource group")
	}
	return nil
}

// ReplaceDeviceModel puts to where the revisions of the spec name from.
func (s *DeploymentGroupSpec) ReplaceDeviceModel(from, to devicemodelentity.DeviceModelID) {
	for _, r := range []*DeploymentGroupRevisionSpec{&s.Revision, s.ModelRevision} {
		if r != nil && r.DeviceModelID != nil && *r.DeviceModelID == from {
			r.DeviceModelID = &to
		}
	}
}
