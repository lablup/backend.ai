package resolver

import (
	"context"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/clientipmaskingapi"
	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// clientIPMaskingPolicyTypeName is the GraphQL type name of a client IP masking policy, the type name of its Relay id.
const clientIPMaskingPolicyTypeName = "ClientIPMaskingPolicy"

// The GraphQL enums are the upper-case spelling of the values of the domain.
func targetToGQL(t clientipmasking.Target) gen.ClientIPMaskingTarget {
	return gen.ClientIPMaskingTarget(strings.ToUpper(string(t)))
}

func targetFromGQL(t gen.ClientIPMaskingTarget) clientipmasking.Target {
	return clientipmasking.Target(strings.ToLower(string(t)))
}

func modeToGQL(m clientipmasking.Mode) gen.ClientIPMaskingMode {
	return gen.ClientIPMaskingMode(strings.ToUpper(string(m)))
}

func modeFromGQL(m gen.ClientIPMaskingMode) clientipmasking.Mode {
	return clientipmasking.Mode(strings.ToLower(string(m)))
}

func clientIPMaskingPolicyID(id uuid.UUID) entity.ClientIPMaskingPolicyID {
	return entity.NewID[entity.ClientIPMaskingPolicyKind](id)
}

func clientIPMaskingPolicyIDs(ids []uuid.UUID) []entity.ClientIPMaskingPolicyID {
	out := make([]entity.ClientIPMaskingPolicyID, len(ids))
	for i, id := range ids {
		out[i] = clientIPMaskingPolicyID(id)
	}
	return out
}

func clientIPMaskingPolicyNode(v clientipmasking.Policy) *gen.ClientIPMaskingPolicy {
	return &gen.ClientIPMaskingPolicy{
		ID:         compat.EncodeID(clientIPMaskingPolicyTypeName, v.ID),
		EntityID:   v.ID.UUID(),
		TargetType: targetToGQL(v.TargetType),
		Mode:       modeToGQL(v.Mode),
		Ipv4Prefix: v.IPv4Prefix,
		Ipv6Prefix: v.IPv6Prefix,
		CreatedAt:  v.CreatedAt,
		UpdatedAt:  v.UpdatedAt,
	}
}

func clientIPMaskingPolicyPayload(res query.Partial[entity.ClientIPMaskingPolicyID, clientipmasking.Policy]) *gen.PartialBulkClientIPMaskingPolicyPayload {
	out := &gen.PartialBulkClientIPMaskingPolicyPayload{
		Successes: make([]*gen.ClientIPMaskingPolicy, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, clientIPMaskingPolicyNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: clientipmaskingapi.FailureMessage(f.Err)})
	}
	return out
}

func clientIPMaskingPolicyPage(res query.Result[clientipmasking.Policy]) *gen.ClientIPMaskingPolicyPage {
	out := &gen.ClientIPMaskingPolicyPage{Items: make([]*gen.ClientIPMaskingPolicy, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, clientIPMaskingPolicyNode(v))
	}
	return out
}

func clientIPMaskingPolicyCreateInput(in gen.CreateClientIPMaskingPolicyInput) clientipmasking.CreateInput {
	return clientipmasking.CreateInput{
		TargetType: targetFromGQL(in.TargetType), Mode: modeFromGQL(in.Mode),
		IPv4Prefix: in.Ipv4Prefix, IPv6Prefix: in.Ipv6Prefix,
	}
}

// clientIPMaskingPolicyUpdateInput converts an update input. A prefix left out is omitted and
// one sent as null is the default width.
func clientIPMaskingPolicyUpdateInput(in gen.UpdateClientIPMaskingPolicyInput) clientipmasking.UpdateInput {
	var out clientipmasking.UpdateInput
	if in.Mode != nil {
		out.Mode = patch.Set(modeFromGQL(*in.Mode))
	}
	out.IPv4Prefix = prefixPatch(in.Ipv4Prefix)
	out.IPv6Prefix = prefixPatch(in.Ipv6Prefix)
	return out
}

func prefixPatch(v graphql.Omittable[*int]) patch.Value[int] {
	n, ok := v.ValueOK()
	switch {
	case !ok:
		return patch.Value[int]{}
	case n == nil:
		return patch.Null[int]()
	}
	return patch.Set(*n)
}

func clientIPMaskingPolicyOrders(keys []*gen.ClientIPMaskingPolicyOrderBy) []query.Order[clientipmasking.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[clientipmasking.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[clientipmasking.OrderField]{Field: clientipmasking.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[clientipmasking.OrderField]{Field: clientipmasking.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		}
	}
	return out
}

func clientIPMaskingPolicyAdminFilter(f gen.AdminClientIPMaskingPolicyFilter) (clientipmasking.Filter, error) {
	out := clientipmasking.Filter{
		EntityID:  uuidFilter(f.EntityID),
		CreatedAt: timeFilter(f.CreatedAt),
		UpdatedAt: timeFilter(f.UpdatedAt),
	}
	if t := f.TargetType; t != nil {
		out.TargetType = enumFilter[gen.ClientIPMaskingTarget, clientipmasking.Target](t.Equals, t.NotEquals, t.In, t.NotIn)
	}
	if m := f.Mode; m != nil {
		out.Mode = enumFilter[gen.ClientIPMaskingMode, clientipmasking.Mode](m.Equals, m.NotEquals, m.In, m.NotIn)
	}
	var err error
	out.Labels = entityLabelRelationFilter(f.Labels)
	if out.And, err = clientIPMaskingPolicyNestedFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = clientIPMaskingPolicyNestedFilters(f.Or); err != nil {
		return out, err
	}
	out.Not, err = clientIPMaskingPolicyNestedFilters(f.Not)
	return out, err
}

func clientIPMaskingPolicyNestedFilters(list []*gen.AdminClientIPMaskingPolicyFilter) ([]clientipmasking.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]clientipmasking.Filter, len(list))
	for i, f := range list {
		c, err := clientIPMaskingPolicyAdminFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// clientIPMaskingPolicyNodes is the batch function of the ClientIPMaskingPolicy loader: it
// reads the policies of keys in one bulk get and answers one node per key, in the order of
// keys. One that is missing or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) clientIPMaskingPolicyNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ClientIPMaskingPolicyID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, clientIPMaskingPolicyID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.ClientIPMaskingPolicies.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.ClientIPMaskingPolicy, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = clientIPMaskingPolicyNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}
