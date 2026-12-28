package resourceopts

import (
	"math/big"
	"slices"
)

// quantityScale is the digits after the point of numeric(24,6), the column of a slot quantity.
const quantityScale = 6

// RequiredSlotRefusal is why the request of one kernel is refused, empty when it is not: a
// required slot it names is requested above 0, after the rounding of numeric(24,6). cuda.mem 0 is
// taken beside a GPU asked above 0 as whole devices, shares or devices, the number of whole
// devices kept beside the slots: the memory of the GPU then follows from them. required are the
// names of the required and enabled slots. A quantity that is not a number is left to the check
// of its caller.
func RequiredSlotRefusal(required []string, slots []Slot, devices int32) string {
	gpu := devices > 0 || slices.ContainsFunc(slots, func(s Slot) bool {
		q, ok := quantity(s)
		return ok && q.Sign() > 0 && (s.SlotName == SlotCudaDevice || s.SlotName == SlotCudaShares)
	})
	// numeric rounds half away from zero: below half of its last digit is stored as 0.
	half := new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Mul(big.NewInt(2), new(big.Int).Exp(big.NewInt(10), big.NewInt(quantityScale), nil)))
	for _, s := range slots {
		if !slices.Contains(required, s.SlotName) || (gpu && s.SlotName == SlotCudaMem) {
			continue
		}
		if q, ok := quantity(s); ok && q.Sign() >= 0 && q.Cmp(half) < 0 {
			return "the required resource slot " + s.SlotName + " is requested as 0: request more than 0"
		}
	}
	return ""
}

func quantity(s Slot) (*big.Rat, bool) {
	return new(big.Rat).SetString(s.Quantity)
}
