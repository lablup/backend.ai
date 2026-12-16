package session

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// KernelGroupFilter is the filter of the kernel groups of a session.
type KernelGroupFilter struct {
	ID        *query.UUIDFilter
	Role      *query.StringFilter
	ImageID   *query.UUIDFilter
	CreatedAt *query.TimeFilter
}

// KernelGroupOrderField is a field the kernel groups are sorted by.
type KernelGroupOrderField int

// The order fields of the kernel groups.
const (
	KernelGroupOrderRole KernelGroupOrderField = iota
	KernelGroupOrderCreatedAt
)

// KernelGroupQuery is a read of the kernel groups of a session: the filter, the order and the
// page. An empty order keeps the main group first.
type KernelGroupQuery struct {
	Filter KernelGroupFilter
	Order  []query.Order[KernelGroupOrderField]
	Page   query.Page
}

// SelectKernelGroups filters, sorts and pages the kernel groups of a session.
func SelectKernelGroups(groups []KernelGroup, q KernelGroupQuery) query.Result[KernelGroup] {
	f := q.Filter
	var kept []KernelGroup
	for _, g := range groups {
		var image *uuid.UUID
		if g.ImageID != nil {
			id := g.ImageID.UUID()
			image = &id
		}
		if matchUUID(f.ID, g.ID.UUID()) && matchString(f.Role, g.Role) && matchOptionalUUID(f.ImageID, image) && matchTime(f.CreatedAt, &g.CreatedAt) {
			kept = append(kept, g)
		}
	}
	for i := len(q.Order) - 1; i >= 0; i-- {
		o := q.Order[i]
		slices.SortStableFunc(kept, func(a, b KernelGroup) int {
			var c int
			switch o.Field {
			case KernelGroupOrderRole:
				c = cmp.Compare(a.Role, b.Role)
			case KernelGroupOrderCreatedAt:
				c = a.CreatedAt.Compare(b.CreatedAt)
			}
			return direct(c, o.Direction)
		})
	}
	return pageOf(kept, q.Page)
}

// KernelFilter is the filter of the kernels of a session.
type KernelFilter struct {
	ID            *query.UUIDFilter
	SessionID     *query.UUIDFilter
	KernelGroupID *query.UUIDFilter
	AgentID       *query.UUIDFilter
	State         *query.EnumFilter[string]
	Result        *query.EnumFilter[Result]
	CreatedAt     *query.TimeFilter
	StartedAt     *query.TimeFilter
	TerminatedAt  *query.TimeFilter
}

// KernelOrderField is a field the kernels are sorted by.
type KernelOrderField int

// The order fields of the kernels.
const (
	KernelOrderCreatedAt KernelOrderField = iota
	KernelOrderTerminatedAt
	KernelOrderStateChangedAt
	KernelOrderClusterIdx
)

// KernelQuery is a read of the kernels of a session. An empty order keeps the order of the
// local rank.
type KernelQuery struct {
	Filter KernelFilter
	Order  []query.Order[KernelOrderField]
	Page   query.Page
}

// SelectKernels filters, sorts and pages the kernels of a session. Without a condition on state
// only the current kernels are kept; a condition on state also reaches the kernels a rerun ended.
func SelectKernels(kernels []Kernel, q KernelQuery) query.Result[Kernel] {
	f := q.Filter
	var kept []Kernel
	for _, k := range kernels {
		var agent *uuid.UUID
		if k.AgentID != nil {
			id := k.AgentID.UUID()
			agent = &id
		}
		if f.State == nil && !k.IsCurrent {
			continue
		}
		if matchUUID(f.ID, k.ID.UUID()) && matchUUID(f.SessionID, k.SessionID.UUID()) && matchUUID(f.KernelGroupID, k.KernelGroupID.UUID()) && matchOptionalUUID(f.AgentID, agent) &&
			matchEnum(f.State, k.State) && matchEnum(f.Result, k.Result) && matchTime(f.CreatedAt, &k.CreatedAt) &&
			matchTime(f.StartedAt, k.StartedAt) && matchTime(f.TerminatedAt, k.TerminatedAt) {
			kept = append(kept, k)
		}
	}
	for i := len(q.Order) - 1; i >= 0; i-- {
		o := q.Order[i]
		slices.SortStableFunc(kept, func(a, b Kernel) int {
			var c int
			switch o.Field {
			case KernelOrderCreatedAt:
				c = a.CreatedAt.Compare(b.CreatedAt)
			case KernelOrderTerminatedAt:
				c = compareTime(a.TerminatedAt, b.TerminatedAt)
			case KernelOrderStateChangedAt:
				c = a.StateChangedAt.Compare(b.StateChangedAt)
			case KernelOrderClusterIdx:
				c = cmp.Compare(a.ClusterIdx, b.ClusterIdx)
			}
			return direct(c, o.Direction)
		})
	}
	return pageOf(kept, q.Page)
}

func direct(c int, d query.Direction) int {
	if d == query.Desc {
		return -c
	}
	return c
}

// compareTime orders a time that is not set after one that is.
func compareTime(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return a.Compare(*b)
}

func pageOf[T any](items []T, p query.Page) query.Result[T] {
	total := len(items)
	off := min(p.EffectiveOffset(), total)
	end := min(off+p.EffectiveLimit(), total)
	return query.Result[T]{Items: items[off:end], Total: total, HasNext: end < total, HasPrevious: off > 0}
}

func matchUUID(f *query.UUIDFilter, id uuid.UUID) bool {
	if f == nil {
		return true
	}
	return (f.Equals == nil || *f.Equals == id) && (f.NotEquals == nil || *f.NotEquals != id) &&
		(f.In == nil || slices.Contains(f.In, id)) && (f.NotIn == nil || !slices.Contains(f.NotIn, id))
}

// matchOptionalUUID matches a column that may be NULL: a NULL row fails every positive
// operator and passes the negative ones.
func matchOptionalUUID(f *query.UUIDFilter, id *uuid.UUID) bool {
	if f == nil {
		return true
	}
	if id == nil {
		return f.Equals == nil && f.In == nil
	}
	return matchUUID(f, *id)
}

func matchTime(f *query.TimeFilter, t *time.Time) bool {
	if f == nil {
		return true
	}
	if t == nil {
		return f.Before == nil && f.After == nil && f.Equals == nil
	}
	return (f.Before == nil || t.Before(*f.Before)) && (f.After == nil || t.After(*f.After)) &&
		(f.Equals == nil || t.Equal(*f.Equals)) && (f.NotEquals == nil || !t.Equal(*f.NotEquals))
}

func matchEnum[T ~string](f *query.EnumFilter[T], v T) bool {
	if f == nil {
		return true
	}
	return (f.Equals == nil || *f.Equals == v) && (f.NotEquals == nil || *f.NotEquals != v) &&
		(f.In == nil || slices.Contains(f.In, v)) && (f.NotIn == nil || !slices.Contains(f.NotIn, v))
}

func matchString(f *query.StringFilter, s string) bool {
	if f == nil {
		return true
	}
	fold := strings.ToLower(s)
	test := func(want *string, ignoreCase bool, ok func(have, want string) bool, negate bool) bool {
		if want == nil {
			return true
		}
		have, w := s, *want
		if ignoreCase {
			have, w = fold, strings.ToLower(w)
		}
		return ok(have, w) != negate
	}
	eq := func(a, b string) bool { return a == b }
	return test(f.Equals, false, eq, false) && test(f.NotEquals, false, eq, true) &&
		test(f.Contains, false, strings.Contains, false) && test(f.NotContains, false, strings.Contains, true) &&
		test(f.StartsWith, false, strings.HasPrefix, false) && test(f.NotStartsWith, false, strings.HasPrefix, true) &&
		test(f.EndsWith, false, strings.HasSuffix, false) && test(f.NotEndsWith, false, strings.HasSuffix, true) &&
		test(f.IEquals, true, eq, false) && test(f.INotEquals, true, eq, true) &&
		test(f.IContains, true, strings.Contains, false) && test(f.INotContains, true, strings.Contains, true) &&
		test(f.IStartsWith, true, strings.HasPrefix, false) && test(f.INotStartsWith, true, strings.HasPrefix, true) &&
		test(f.IEndsWith, true, strings.HasSuffix, false) && test(f.INotEndsWith, true, strings.HasSuffix, true) &&
		matchStringList(f, s, fold)
}

// matchStringList applies the list operators. An empty In matches nothing and an empty NotIn
// matches everything; a nil list is not set.
func matchStringList(f *query.StringFilter, s, fold string) bool {
	folded := func(vs []string) bool {
		return slices.ContainsFunc(vs, func(v string) bool { return strings.ToLower(v) == fold })
	}
	return (f.In == nil || slices.Contains(f.In, s)) && (f.NotIn == nil || !slices.Contains(f.NotIn, s)) &&
		(f.IIn == nil || folded(f.IIn)) && (f.INotIn == nil || !folded(f.INotIn))
}

// MainGroup returns the main kernel group.
func MainGroup(groups []KernelGroup) (KernelGroup, bool) {
	i := slices.IndexFunc(groups, func(g KernelGroup) bool { return g.Role == MainRole })
	if i < 0 {
		return KernelGroup{}, false
	}
	return groups[i], true
}

// KernelsOfGroup returns the kernels of one kernel group.
func KernelsOfGroup(kernels []Kernel, id entity.KernelGroupID) []Kernel {
	return slices.DeleteFunc(slices.Clone(kernels), func(k Kernel) bool { return k.KernelGroupID != id })
}

// GroupByID returns the kernel group of id.
func GroupByID(groups []KernelGroup, id entity.KernelGroupID) (KernelGroup, bool) {
	i := slices.IndexFunc(groups, func(g KernelGroup) bool { return g.ID == id })
	if i < 0 {
		return KernelGroup{}, false
	}
	return groups[i], true
}

// AllocationFilter is the filter of the resource allocations of a session.
type AllocationFilter struct {
	ID              *query.UUIDFilter
	KernelID        *query.UUIDFilter
	ResourceGroupID *query.UUIDFilter
	SlotName        *query.StringFilter
	Requested       *query.DecimalFilter
	Used            *query.DecimalFilter
	FreedAt         *query.TimeFilter
}

// AllocationOrderField is a field the resource allocations are sorted by.
type AllocationOrderField int

// The order fields of the resource allocations.
const (
	AllocationOrderCreatedAt AllocationOrderField = iota
	AllocationOrderSlotName
	AllocationOrderRequested
	AllocationOrderUsed
)

// AllocationQuery is a read of the resource allocations of a session. An empty order keeps the
// order of the slot name.
type AllocationQuery struct {
	Filter AllocationFilter
	Order  []query.Order[AllocationOrderField]
	Page   query.Page
}

// SelectAllocations filters, sorts and pages the resource allocations of a session. A quantity
// that is not set (used before the kernel starts) fails every operator but notEquals. A value of
// the filter that is not a decimal number is invalid input.
func SelectAllocations(items []Allocation, q AllocationQuery) (query.Result[Allocation], error) {
	f := q.Filter
	for _, d := range []*query.DecimalFilter{f.Requested, f.Used} {
		if err := checkDecimals(d); err != nil {
			return query.Result[Allocation]{}, err
		}
	}
	var kept []Allocation
	for _, a := range items {
		if matchUUID(f.ID, a.ID.UUID()) && matchUUID(f.KernelID, a.KernelID.UUID()) && matchUUID(f.ResourceGroupID, a.ResourceGroupID.UUID()) &&
			matchString(f.SlotName, a.SlotName) && matchDecimal(f.Requested, &a.Requested) && matchDecimal(f.Used, a.Used) &&
			matchTime(f.FreedAt, a.FreedAt) {
			kept = append(kept, a)
		}
	}
	slices.SortStableFunc(kept, func(a, b Allocation) int {
		return cmp.Or(cmp.Compare(a.SlotName, b.SlotName), cmp.Compare(a.KernelID.String(), b.KernelID.String()))
	})
	for i := len(q.Order) - 1; i >= 0; i-- {
		o := q.Order[i]
		slices.SortStableFunc(kept, func(a, b Allocation) int {
			var c int
			switch o.Field {
			case AllocationOrderCreatedAt:
				c = a.CreatedAt.Compare(b.CreatedAt)
			case AllocationOrderSlotName:
				c = cmp.Compare(a.SlotName, b.SlotName)
			case AllocationOrderRequested:
				c = compareDecimal(&a.Requested, &b.Requested)
			case AllocationOrderUsed:
				c = compareDecimal(a.Used, b.Used)
			}
			return direct(c, o.Direction)
		})
	}
	return pageOf(kept, q.Page), nil
}

// checkDecimals rejects an operand of a filter that is not a decimal number, so the comparison
// below reads only numbers: the quantities of the rows are numeric values of the database.
func checkDecimals(f *query.DecimalFilter) error {
	if f == nil {
		return nil
	}
	for _, d := range []*query.Decimal{f.Equals, f.NotEquals, f.GreaterThan, f.GreaterThanOrEqual, f.LessThan, f.LessThanOrEqual} {
		if d != nil && !d.Valid() {
			return invalid(errcode.Read, fmt.Sprintf("%q is not a decimal number", string(*d)))
		}
	}
	return nil
}

// compareDecimal orders a quantity that is not set after one that is.
func compareDecimal(a, b *string) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return parseDecimal(*a).Cmp(parseDecimal(*b))
}

func parseDecimal(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return new(big.Rat)
	}
	return r
}

// matchDecimal matches a quantity that may be unset: an unset one fails every operator but
// notEquals.
func matchDecimal(f *query.DecimalFilter, v *string) bool {
	if f == nil {
		return true
	}
	if v == nil {
		return f.Equals == nil && f.GreaterThan == nil && f.GreaterThanOrEqual == nil && f.LessThan == nil && f.LessThanOrEqual == nil
	}
	have := parseDecimal(*v)
	test := func(want *query.Decimal, ok func(c int) bool) bool {
		return want == nil || ok(have.Cmp(parseDecimal(string(*want))))
	}
	return test(f.Equals, func(c int) bool { return c == 0 }) && test(f.NotEquals, func(c int) bool { return c != 0 }) &&
		test(f.GreaterThan, func(c int) bool { return c > 0 }) && test(f.GreaterThanOrEqual, func(c int) bool { return c >= 0 }) &&
		test(f.LessThan, func(c int) bool { return c < 0 }) && test(f.LessThanOrEqual, func(c int) bool { return c <= 0 })
}
