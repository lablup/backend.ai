package session

import (
	"fmt"
	"math/big"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// The slots of a GPU request. cuda.mem is the only GPU slot: it holds the requests, the
// reservations, the limits and the usage, in bytes. cuda.shares and cuda.device are inputs that
// are converted into cuda.mem and the number of whole devices.
const (
	SlotCudaMem    = "cuda.mem"
	SlotCudaShares = "cuda.shares"
	SlotCudaDevice = "cuda.device"
)

// DefaultCudaShareUnitMemory is the memory in bytes that one cuda.shares stands for when the
// scheduling profile of the resource group sets none.
const DefaultCudaShareUnitMemory int64 = 2 << 30

// GPUInput is the slots of a kernel group after the GPU input is converted, and the number of
// whole devices each kernel asks for (0 for a request of memory).
type GPUInput struct {
	Slots   []SlotInput
	Devices int32
}

// ConvertGPUSlots turns the GPU input of a kernel group into the slots a session holds. Every
// input path calls it before the slots are resolved.
//
//   - cuda.mem stays.
//   - cuda.shares s becomes cuda.mem s times unitMemory, which must be a whole number of bytes.
//   - cuda.device n becomes cuda.mem 0 and n whole devices: the scheduler settles the memory of
//     the allocation as the device memory of the agent times n.
//
// A slot of quantity 0 is no request. More than one of the three slots is rejected. The result
// keeps the order of the slots, and the devices are 0 for a request of memory.
func ConvertGPUSlots(slots []SlotInput, unitMemory int64) (GPUInput, error) {
	op := errcode.Create
	var asked []string
	for _, s := range slots {
		switch s.SlotName {
		case SlotCudaMem, SlotCudaShares, SlotCudaDevice:
			q, ok := new(big.Rat).SetString(s.Quantity)
			if !ok || q.Sign() < 0 {
				return GPUInput{}, invalid(op, fmt.Sprintf("the quantity of %s is not a non-negative number", s.SlotName))
			}
			if q.Sign() != 0 {
				asked = append(asked, s.SlotName)
			}
		}
	}
	if len(asked) > 1 {
		return GPUInput{}, invalid(op, fmt.Sprintf("%s, %s and %s cannot be combined in one request", SlotCudaMem, SlotCudaShares, SlotCudaDevice))
	}
	out := make([]SlotInput, 0, len(slots))
	var devices int32
	for _, s := range slots {
		switch s.SlotName {
		case SlotCudaMem, SlotCudaShares, SlotCudaDevice:
		default:
			out = append(out, s)
			continue
		}
		q, _ := new(big.Rat).SetString(s.Quantity)
		if q.Sign() == 0 {
			continue
		}
		switch s.SlotName {
		case SlotCudaMem:
			out = append(out, s)
		case SlotCudaShares:
			mem := new(big.Rat).Mul(q, new(big.Rat).SetInt64(unitMemory))
			if !mem.IsInt() {
				return GPUInput{}, invalid(op, fmt.Sprintf("%s %s of a memory unit of %d bytes is not a whole number of bytes", SlotCudaShares, s.Quantity, unitMemory))
			}
			out = append(out, SlotInput{SlotName: SlotCudaMem, Quantity: mem.Num().String()})
		case SlotCudaDevice:
			if !q.IsInt() || !q.Num().IsInt64() || q.Num().Int64() > int64(MaxCudaDevices) {
				return GPUInput{}, invalid(op, fmt.Sprintf("%s is a whole number of devices of at most %d", SlotCudaDevice, MaxCudaDevices))
			}
			devices = int32(q.Num().Int64())
			out = append(out, SlotInput{SlotName: SlotCudaMem, Quantity: "0"})
		}
	}
	return GPUInput{Slots: out, Devices: devices}, nil
}

// MaxCudaDevices is the most whole devices one kernel asks for.
const MaxCudaDevices = 64
