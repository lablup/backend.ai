package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/retentionpolicyapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
)

// retentionPolicyTypeName is the GraphQL type name of a retention policy, the type name of its Relay id.
const retentionPolicyTypeName = "RetentionPolicy"

// The GraphQL category is the upper-case spelling of the value of the domain.
func categoryToGQL(c retentionpolicy.Category) gen.RetentionCategory {
	return gen.RetentionCategory(strings.ToUpper(string(c)))
}

func categoryFromGQL(c gen.RetentionCategory) retentionpolicy.Category {
	return retentionpolicy.Category(strings.ToLower(string(c)))
}

func retentionPolicyID(id uuid.UUID) entity.RetentionPolicyID {
	return entity.NewID[entity.RetentionPolicyKind](id)
}

func retentionPolicyIDs(ids []uuid.UUID) []entity.RetentionPolicyID {
	out := make([]entity.RetentionPolicyID, len(ids))
	for i, id := range ids {
		out[i] = retentionPolicyID(id)
	}
	return out
}

func retentionPolicyNode(v retentionpolicy.Policy) *gen.RetentionPolicy {
	return &gen.RetentionPolicy{
		ID:                  compat.EncodeID(retentionPolicyTypeName, v.ID),
		EntityID:            v.ID.UUID(),
		Category:            categoryToGQL(v.Category),
		RetentionPeriodDays: v.RetentionPeriodDays,
		Enabled:             v.Enabled,
		LastSweptAt:         v.LastSweptAt,
		CreatedAt:           v.CreatedAt,
		UpdatedAt:           v.UpdatedAt,
	}
}

func retentionPolicyPayload(res query.Partial[entity.RetentionPolicyID, retentionpolicy.Policy]) *gen.PartialBulkRetentionPolicyPayload {
	out := &gen.PartialBulkRetentionPolicyPayload{
		Successes: make([]*gen.RetentionPolicy, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, retentionPolicyNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: retentionpolicyapi.FailureMessage(f.Err)})
	}
	return out
}

func retentionPolicyPage(res query.Result[retentionpolicy.Policy]) *gen.RetentionPolicyPage {
	out := &gen.RetentionPolicyPage{Items: make([]*gen.RetentionPolicy, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, retentionPolicyNode(v))
	}
	return out
}

func retentionPolicyCreateInput(in gen.CreateRetentionPolicyInput) retentionpolicy.CreateInput {
	return retentionpolicy.CreateInput{Category: categoryFromGQL(in.Category), RetentionPeriodDays: in.RetentionPeriodDays, Enabled: in.Enabled}
}

func retentionPolicyUpdateInput(in gen.UpdateRetentionPolicyInput) retentionpolicy.UpdateInput {
	return retentionpolicy.UpdateInput{RetentionPeriodDays: in.RetentionPeriodDays, Enabled: in.Enabled}
}

func retentionPolicyOrders(keys []*gen.RetentionPolicyOrderBy) []query.Order[retentionpolicy.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[retentionpolicy.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.Category != nil:
			out = append(out, query.Order[retentionpolicy.OrderField]{Field: retentionpolicy.OrderCategory, Direction: orderDirection(*k.Category)})
		case k.CreatedAt != nil:
			out = append(out, query.Order[retentionpolicy.OrderField]{Field: retentionpolicy.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
	}
	return out
}

func retentionPolicyAdminFilter(f gen.AdminRetentionPolicyFilter) (retentionpolicy.Filter, error) {
	out := retentionpolicy.Filter{
		EntityID:    uuidFilter(f.EntityID),
		Enabled:     f.Enabled,
		LastSweptAt: timeFilter(f.LastSweptAt),
		CreatedAt:   timeFilter(f.CreatedAt),
		UpdatedAt:   timeFilter(f.UpdatedAt),
	}
	if c := f.Category; c != nil {
		out.Category = enumFilter[gen.RetentionCategory, retentionpolicy.Category](c.Equals, c.NotEquals, c.In, c.NotIn)
	}
	var err error
	out.Labels = entityLabelRelationFilter(f.Labels)
	if out.And, err = retentionPolicyNestedFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = retentionPolicyNestedFilters(f.Or); err != nil {
		return out, err
	}
	out.Not, err = retentionPolicyNestedFilters(f.Not)
	return out, err
}

func retentionPolicyNestedFilters(list []*gen.AdminRetentionPolicyFilter) ([]retentionpolicy.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]retentionpolicy.Filter, len(list))
	for i, f := range list {
		c, err := retentionPolicyAdminFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// retentionPolicyNodes is the batch function of the RetentionPolicy loader: it
// reads the policies of keys in one bulk get and answers one node per key, in the order of
// keys. One that is missing or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) retentionPolicyNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.RetentionPolicyID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, retentionPolicyID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.RetentionPolicies.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.RetentionPolicy, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = retentionPolicyNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}
