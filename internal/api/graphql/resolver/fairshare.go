package resolver

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/fairshareapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
)

const (
	domainFairShareTypeName  = "DomainFairShare"
	projectFairShareTypeName = "ProjectFairShare"
	userFairShareTypeName    = "UserFairShare"

	dateLayout = "2006-01-02"

	// userFairShareIDParts is the type name and the three uuids of the id of a user fair share.
	userFairShareIDParts = 4
)

// fairShareFilter is a filter of the three fair share kinds, field by field: the generated
// admin and scoped filter types of a kind differ in the type they nest, not in their fields.
type fairShareFilter struct {
	resourceGroup, domain, project, user *gen.UUIDFilter
	factor                               *gen.DecimalFilter
	lastCalculated                       *gen.DateTimeFilter
}

func (f fairShareFilter) filter() fairshare.Filter {
	return fairshare.Filter{
		ResourceGroupID: uuidFilter(f.resourceGroup), DomainID: uuidFilter(f.domain),
		ProjectID: uuidFilter(f.project), UserID: uuidFilter(f.user),
		FairShareFactor: decimalFilter(f.factor), LastCalculatedAt: timeFilter(f.lastCalculated),
	}
}

// nestFairShareFilters converts the And, Or and Not lists of a filter with conv.
func nestFairShareFilters[T any](list []*T, conv func(T) fairshare.Filter) []fairshare.Filter {
	if list == nil {
		return nil
	}
	out := make([]fairshare.Filter, len(list))
	for i, f := range list {
		out[i] = conv(*f)
	}
	return out
}

func fairShareOrders(keys []orderKey) []query.Order[fairshare.OrderField] {
	out := make([]query.Order[fairshare.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.factor != nil:
			out = append(out, query.Order[fairshare.OrderField]{Field: fairshare.OrderFairShareFactor, Direction: orderDirection(*k.factor)})
		case k.createdAt != nil:
			out = append(out, query.Order[fairshare.OrderField]{Field: fairshare.OrderCreatedAt, Direction: orderDirection(*k.createdAt)})
		}
	}
	return out
}

// orderKey is one key of the order of a fair share search.
type orderKey struct {
	factor, createdAt *gen.OrderDirection
}

// fairShareSearch builds the search input of the page arguments.
func fairShareSearch(ctx context.Context, f fairshare.Filter, orders []orderKey, limit, offset *int) (fairshare.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return fairshare.SearchInput{}, err
	}
	return fairshare.SearchInput{Filter: f, Order: fairShareOrders(orders), Page: page, Skip: pageSkip(ctx)}, nil
}

// inResourceGroup is the scoped search input of the fair shares of one resource group.
func inResourceGroup(rg uuid.UUID, in fairshare.SearchInput) fairshareapi.ScopedSearchInput {
	return fairshareapi.ScopedSearchInput{ResourceGroups: []entity.ResourceGroupID{resourceGroupID(rg)}, SearchInput: in}
}

func scopeOf(ids []uuid.UUID) []entity.ResourceGroupID { return fairshareapi.ResourceGroups(ids) }

func decimalOut(d query.Decimal) scalar.Decimal { return scalar.Decimal(d) }

func decimalOutPtr(d *query.Decimal) *scalar.Decimal {
	if d == nil {
		return nil
	}
	v := scalar.Decimal(*d)
	return &v
}

func dateOutPtr(t *time.Time) *scalar.Date {
	if t == nil {
		return nil
	}
	v := scalar.Date(t.UTC().Format(dateLayout))
	return &v
}

func slotsOut(list []fairshare.Slot) []*gen.ResourceSlotQuantity {
	out := make([]*gen.ResourceSlotQuantity, len(list))
	for i, s := range list {
		out[i] = &gen.ResourceSlotQuantity{SlotName: s.Name, Quantity: decimalOut(s.Quantity)}
	}
	return out
}

func snapshotOut(s fairshare.Snapshot) *gen.FairShareCalculationSnapshot {
	return &gen.FairShareCalculationSnapshot{
		FairShareFactor: decimalOut(s.FairShareFactor), NormalizedUsage: decimalOut(s.NormalizedUsage),
		TotalDecayedUsage: slotsOut(s.TotalDecayedUsage), AverageDailyDecayedUsage: slotsOut(s.AverageDailyDecayedUsage()),
		LookbackStart: dateOutPtr(s.LookbackStart), LookbackEnd: dateOutPtr(s.LookbackEnd), LastCalculatedAt: s.LastCalculatedAt,
	}
}

func decimalIn(d *scalar.Decimal) *query.Decimal {
	return decimalPtr(d)
}

// nodeOf reads the node of type name with key, as a typed node: nil when it is missing.
func nodeOf[T gen.Node](ctx context.Context, r *Resolver, name string, key nodeKey) (T, error) {
	var zero T
	loader, ok := r.loadersOf(ctx).nodes[name]
	if !ok {
		return zero, nil
	}
	n, err := loader.Load(ctx, key)
	if err != nil {
		return zero, err
	}
	v, _ := n.(T)
	return v, nil
}

func (r *Resolver) fairShareResourceGroup(ctx context.Context, id uuid.UUID) (*gen.ResourceGroup, error) {
	return nodeOf[*gen.ResourceGroup](ctx, r, resourceGroupTypeName, nodeKey{First: id})
}
