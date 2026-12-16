package resolver

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/usagebucketapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
)

const dateLayout = "2006-01-02"

// usageFilterFields are the fields the admin, the scoped and the parent-list filter of a usage
// bucket share. A kind that has no project or user leaves them nil.
type usageFilterFields struct {
	FieldID, ResourceGroupID, DomainID, ProjectID, UserID *gen.UUIDFilter
	PeriodStart, PeriodEnd                                *gen.DateFilter
}

func (f usageFilterFields) filter() (usagebucket.Filter, error) {
	out := usagebucket.Filter{
		ID: uuidFilter(f.FieldID), ResourceGroupID: uuidFilter(f.ResourceGroupID), DomainID: uuidFilter(f.DomainID),
		ProjectID: uuidFilter(f.ProjectID), UserID: uuidFilter(f.UserID),
	}
	var err error
	if out.PeriodStart, err = usageDateFilter(f.PeriodStart); err != nil {
		return out, err
	}
	out.PeriodEnd, err = usageDateFilter(f.PeriodEnd)
	return out, err
}

func usageDateFilter(f *gen.DateFilter) (*query.TimeFilter, error) {
	if f == nil {
		return nil, nil
	}
	var ts [4]*time.Time
	for i, d := range []*scalar.Date{f.Before, f.After, f.Equals, f.NotEquals} {
		if d == nil {
			continue
		}
		t, err := time.Parse(dateLayout, string(*d))
		if err != nil {
			return nil, err
		}
		ts[i] = &t
	}
	return usagebucketapi.DateFilter(ts[0], ts[1], ts[2], ts[3]), nil
}

func usageDate(t time.Time) scalar.Date { return scalar.Date(t.Format(dateLayout)) }

func usageQuantities(qs []usagebucket.Quantity) []*gen.ResourceSlotQuantity {
	out := make([]*gen.ResourceSlotQuantity, len(qs))
	for i, q := range qs {
		out[i] = &gen.ResourceSlotQuantity{SlotName: q.SlotName, Quantity: scalar.Decimal(q.Quantity)}
	}
	return out
}

// usageDirection converts the direction of an order key that may be unset.
func usageDirection(d *gen.OrderDirection) *query.Direction {
	if d == nil {
		return nil
	}
	out := orderDirection(*d)
	return &out
}

// usageSearchOrders converts the order keys of a search: each key sets one of the two fields.
func usageSearchOrders[K any](keys []*K, pair func(K) [2]*gen.OrderDirection) []query.Order[usagebucket.OrderField] {
	if keys == nil {
		return nil
	}
	pairs := make([][2]*query.Direction, len(keys))
	for i, k := range keys {
		p := pair(*k)
		pairs[i] = [2]*query.Direction{usageDirection(p[0]), usageDirection(p[1])}
	}
	return usagebucketapi.SearchOrders(pairs)
}

// usageGroupBy returns the group fields of a request. The slot name groups by a string.
func usageGroupBy(k usagebucket.Kind, period *gen.DateTimeGroup, slot *gen.ToManyGroup, target *gen.UUIDGroup) ([]usagebucket.Group, error) {
	var in usagebucketapi.GroupBy
	if period != nil {
		in.PeriodStart = &usagebucketapi.PeriodStartGroup{Interval: string(period.Interval), Timezone: period.Timezone}
	}
	if slot != nil {
		if slot.String == nil {
			return nil, usagebucketapi.InvalidFilter(k, "the slot name groups by a string")
		}
		in.SlotName = &usagebucketapi.GroupFlag{IncludeNull: slot.String.IncludeNull}
	}
	if target != nil {
		in.Target = &usagebucketapi.GroupFlag{IncludeNull: target.IncludeNull}
	}
	return in.Groups(k)
}

func usageDecimal(u usagebucketapi.Usage) *gen.AggregateDecimal {
	return &gen.AggregateDecimal{Count: u.Count, Sum: u.Sum, Min: u.Min, Max: u.Max}
}

// usageScopes converts the resource group ids of a scope.
func usageScopes(ids []uuid.UUID) []entity.ResourceGroupID {
	out := make([]entity.ResourceGroupID, len(ids))
	for i, id := range ids {
		out[i] = entity.NewID[entity.ResourceGroupKind](id)
	}
	return out
}

// relatedNode reads the node of a type that a usage bucket or a fair share refers to by id
// through the loader of the request. It is nil when the type has no loader, or the node is gone or unreadable.
func relatedNode[T gen.Node](ctx context.Context, r *Resolver, typeName string, id uuid.UUID) (T, error) {
	var zero T
	l, ok := r.loadersOf(ctx).nodes[typeName]
	if !ok {
		return zero, nil
	}
	n, err := l.Load(ctx, nodeKey{First: id})
	if err != nil || n == nil {
		return zero, err
	}
	v, _ := n.(T)
	return v, nil
}

// usageBucketNodes reads the usage buckets of the ids with the Ops of the kind and returns the
// node of each key in order: nil for a bucket that is missing or unreadable.
func usageBucketNodes[T gen.Node](ctx context.Context, ops usagebucketapi.Ops, keys []nodeKey, node func(usagebucket.Bucket) T) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []uuid.UUID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, k.First)
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	got, err := ops.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]T, len(got.Successes))
	for _, b := range got.Successes {
		found[b.ID] = node(b)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}
