package resourceallocation

import (
	"math/big"
	"strings"
)

// decimal reads a decimal text. A text that is not a number reads as 0.
func decimal(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return new(big.Rat)
	}
	return r
}

// formatDecimal writes r with at most six fractions and no trailing zero.
func formatDecimal(r *big.Rat) string {
	s := r.FloatString(6)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

// Remaining is what is left of the limits after the used quantities: a limit of nil stays
// unlimited, and a slot that is used beyond its limit has nothing left.
func Remaining(limits []Limit, used []SlotQuantity) []Limit {
	by := make(map[string]*big.Rat, len(used))
	for _, u := range used {
		by[u.SlotName] = decimal(u.Quantity)
	}
	out := make([]Limit, len(limits))
	for i, l := range limits {
		out[i] = Limit{SlotName: l.SlotName}
		if l.Quantity == nil {
			continue
		}
		left := new(big.Rat).Sub(decimal(*l.Quantity), orZero(by[l.SlotName]))
		if left.Sign() < 0 {
			left = new(big.Rat)
		}
		q := formatDecimal(left)
		out[i].Quantity = &q
	}
	return out
}

func orZero(r *big.Rat) *big.Rat {
	if r == nil {
		return new(big.Rat)
	}
	return r
}

// Tighter reports whether the limit a is smaller than b. A limit of nil is no limit, which is
// larger than any quantity.
func Tighter(a, b Limit) bool {
	switch {
	case a.Quantity == nil:
		return false
	case b.Quantity == nil:
		return true
	}
	return decimal(*a.Quantity).Cmp(decimal(*b.Quantity)) < 0
}

// Smallest is the smallest limit of each slot over the lists, in the order of the slots of the
// first list. An unlimited limit of a list does not bound the slot, and a slot that no list
// bounds stays unlimited.
func Smallest(lists ...[]Limit) []Limit {
	if len(lists) == 0 {
		return nil
	}
	out := make([]Limit, len(lists[0]))
	at := make(map[string]int, len(out))
	for i, l := range lists[0] {
		out[i] = Limit{SlotName: l.SlotName}
		at[l.SlotName] = i
	}
	for _, list := range lists {
		for _, l := range list {
			i, ok := at[l.SlotName]
			if !ok {
				at[l.SlotName] = len(out)
				out = append(out, Limit{SlotName: l.SlotName})
				i = len(out) - 1
			}
			if l.Quantity == nil {
				continue
			}
			if out[i].Quantity == nil || decimal(*l.Quantity).Cmp(decimal(*out[i].Quantity)) < 0 {
				q := formatDecimal(decimal(*l.Quantity))
				out[i].Quantity = &q
			}
		}
	}
	return out
}

// Fits reports whether every quantity of the slots is within the limits and, when checkNode
// is set, within the largest free quantity of one agent. A slot with no entry in limits is
// not an active slot and is ignored, as the scheduler ignores a slot it does not know. A slot
// with no entry in maxPerNode has no agent to run on.
func Fits(slots []SlotQuantity, limits []Limit, maxPerNode []SlotQuantity, checkNode bool) bool {
	limit := make(map[string]*string, len(limits))
	for _, l := range limits {
		limit[l.SlotName] = l.Quantity
	}
	node := make(map[string]*big.Rat, len(maxPerNode))
	for _, m := range maxPerNode {
		node[m.SlotName] = decimal(m.Quantity)
	}
	for _, s := range slots {
		q, active := limit[s.SlotName]
		if !active {
			continue
		}
		want := decimal(s.Quantity)
		if q != nil && want.Cmp(decimal(*q)) > 0 {
			return false
		}
		if checkNode {
			free, ok := node[s.SlotName]
			if !ok && want.Sign() > 0 || ok && want.Cmp(free) > 0 {
				return false
			}
		}
	}
	return true
}
