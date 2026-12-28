package resourceopts

import (
	"errors"
	"fmt"
	"math/big"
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

// MaxCudaDevices is the most whole devices one kernel asks for.
const MaxCudaDevices = 64

// Slot is a resource slot of a request: the name of a resource slot type and a quantity.
type Slot struct {
	SlotName string
	// Quantity is a decimal number.
	Quantity string
}

// GPUInput is the slots of a request after the GPU input is converted, and the number of whole
// devices each kernel asks for (0 for a request of memory).
type GPUInput struct {
	Slots   []Slot
	Devices int32
}

// IsGPUSlot is true for the three slots of a GPU request.
func IsGPUSlot(name string) bool {
	return name == SlotCudaMem || name == SlotCudaShares || name == SlotCudaDevice
}

// ConvertGPUSlots turns the GPU input of a request into the slots it holds. The session create
// and the compute schedule call it, in session.CreateInput.Resolve, after the slots are filled
// from the profiles. The write of a deployment revision calls it on the slots of the preset and
// the request.
//
//   - cuda.mem stays.
//   - cuda.mem must be a whole number of bytes.
//   - cuda.shares s becomes cuda.mem s times unitMemory, rounded up to a whole number of bytes.
//   - cuda.device n becomes cuda.mem 0 and n whole devices: the scheduler settles the memory of
//     the allocation as the device memory of the agent times n.
//
// A slot of quantity 0 is no request. More than one of the three slots is rejected. The result
// keeps the order of the slots, and the devices are 0 for a request of memory.
func ConvertGPUSlots(slots []Slot, unitMemory int64) (GPUInput, error) {
	var asked []string
	for _, s := range slots {
		if !IsGPUSlot(s.SlotName) {
			continue
		}
		q, ok := new(big.Rat).SetString(s.Quantity)
		if !ok || q.Sign() < 0 {
			return GPUInput{}, fmt.Errorf("the quantity of %s is not a non-negative number", s.SlotName)
		}
		if s.SlotName == SlotCudaMem && !q.IsInt() {
			return GPUInput{}, fmt.Errorf("%s is a whole number of bytes", SlotCudaMem)
		}
		if q.Sign() != 0 {
			asked = append(asked, s.SlotName)
		}
	}
	if len(asked) > 1 {
		return GPUInput{}, errors.New(SlotCudaMem + ", " + SlotCudaShares + " and " + SlotCudaDevice + " cannot be combined in one request")
	}
	out := make([]Slot, 0, len(slots))
	var devices int32
	for _, s := range slots {
		if !IsGPUSlot(s.SlotName) {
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
			out = append(out, Slot{SlotName: SlotCudaMem, Quantity: ceilInt(mem).String()})
		case SlotCudaDevice:
			if !q.IsInt() || !q.Num().IsInt64() || q.Num().Int64() > int64(MaxCudaDevices) {
				return GPUInput{}, fmt.Errorf("%s is a whole number of devices of at most %d", SlotCudaDevice, MaxCudaDevices)
			}
			devices = int32(q.Num().Int64())
			out = append(out, Slot{SlotName: SlotCudaMem, Quantity: "0"})
		}
	}
	return GPUInput{Slots: out, Devices: devices}, nil
}

// ceilInt rounds a non-negative rational up to an integer.
func ceilInt(r *big.Rat) *big.Int {
	q, m := new(big.Int).QuoRem(r.Num(), r.Denom(), new(big.Int))
	if m.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	return q
}
