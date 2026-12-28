package resourceopts

import (
	"math/big"
	"slices"
)

// quantityScale is the digits after the point of numeric(24,6), the column of a slot quantity.
const quantityScale = 6

// RequiredSlotRefusal is why a request of quantity of slot is refused, empty when it is not: a
// required slot is requested above 0, after the rounding of numeric(24,6). required are the
// names of the required and enabled slots. A quantity that is not a number is left to the
// check of its caller.
func RequiredSlotRefusal(required []string, slot, quantity string) string {
	if !slices.Contains(required, slot) {
		return ""
	}
	q, ok := new(big.Rat).SetString(quantity)
	if !ok || q.Sign() < 0 {
		return ""
	}
	// numeric rounds half away from zero: below half of its last digit is stored as 0.
	half := new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Mul(big.NewInt(2), new(big.Int).Exp(big.NewInt(10), big.NewInt(quantityScale), nil)))
	if q.Cmp(half) >= 0 {
		return ""
	}
	return "the required resource slot " + slot + " is requested as 0: request more than 0"
}
