package session

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

// The slots of a GPU request (resourceopts.ConvertGPUSlots).
const (
	SlotCudaMem    = resourceopts.SlotCudaMem
	SlotCudaShares = resourceopts.SlotCudaShares
	SlotCudaDevice = resourceopts.SlotCudaDevice
)

// DefaultCudaShareUnitMemory is resourceopts.DefaultCudaShareUnitMemory.
const DefaultCudaShareUnitMemory = resourceopts.DefaultCudaShareUnitMemory

// MaxCudaDevices is the most whole devices one kernel asks for.
const MaxCudaDevices = resourceopts.MaxCudaDevices

// GPUInput is the slots of a kernel group after the GPU input is converted, and the number of
// whole devices each kernel asks for (0 for a request of memory).
type GPUInput = resourceopts.GPUInput

// AllocatedGPUSlotPatterns are the SQL LIKE patterns of the slot names that make an allocation a
// GPU one: the GPU slots and the MIG slots `cuda.device:<profile>-mig` of an installation
// upgraded from main. A new request takes no MIG slot (ConvertGPUSlots).
func AllocatedGPUSlotPatterns() []string {
	return []string{SlotCudaMem, SlotCudaShares, SlotCudaDevice, SlotCudaDevice + ":%-mig"}
}

// ConvertGPUSlots turns the GPU input of a kernel group into the slots a session holds, by the
// rules of resourceopts.ConvertGPUSlots.
func ConvertGPUSlots(slots []SlotInput, unitMemory int64) (GPUInput, error) {
	out, err := resourceopts.ConvertGPUSlots(slots, unitMemory)
	if err != nil {
		return GPUInput{}, invalid(errcode.Create, err.Error())
	}
	return out, nil
}
