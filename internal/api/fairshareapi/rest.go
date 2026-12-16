package fairshareapi

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// RestFilter is the filter of a REST search body of a fair share, field by field: the
// generated types of the three tags have the same fields, and a kind sets the ids it has.
type RestFilter struct {
	ResourceGroup, Domain, Project, User *restfilter.UUIDInput
	FairShareFactor                      *restfilter.DecimalInput
	LastCalculatedAt                     *restfilter.DateTimeInput
}

// Filter converts the conditions of the filter, not its And, Or and Not.
func (r RestFilter) Filter() fairshare.Filter {
	return fairshare.Filter{
		ResourceGroupID: restfilter.UUID(r.ResourceGroup), DomainID: restfilter.UUID(r.Domain),
		ProjectID: restfilter.UUID(r.Project), UserID: restfilter.UUID(r.User),
		FairShareFactor: restfilter.Decimal(r.FairShareFactor), LastCalculatedAt: restfilter.DateTime(r.LastCalculatedAt),
	}
}

// OrderKey is one key of the order of a REST search body: the direction of the field it sets.
type OrderKey struct {
	FairShareFactor, CreatedAt *string
}

// Orders converts the order keys of the field type t. A key that sets no field is skipped,
// and a direction that is not asc or desc is invalid input.
func Orders(t entity.Type, keys []OrderKey) ([]query.Order[fairshare.OrderField], error) {
	invalid := func(msg string) error {
		return errcode.NewEntity(t, errcode.Search, errcode.InvalidInput).WithMsg(msg)
	}
	out := make([]query.Order[fairshare.OrderField], 0, len(keys))
	for _, k := range keys {
		var field fairshare.OrderField
		var dir *string
		switch {
		case k.FairShareFactor != nil:
			field, dir = fairshare.OrderFairShareFactor, k.FairShareFactor
		case k.CreatedAt != nil:
			field, dir = fairshare.OrderCreatedAt, k.CreatedAt
		default:
			continue
		}
		d, err := restfilter.Direction(invalid, *dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[fairshare.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

// ResourceGroups converts the ids of a scope.
func ResourceGroups(ids []uuid.UUID) []entity.ResourceGroupID {
	out := make([]entity.ResourceGroupID, len(ids))
	for i, id := range ids {
		out[i] = entity.NewID[entity.ResourceGroupKind](id)
	}
	return out
}
