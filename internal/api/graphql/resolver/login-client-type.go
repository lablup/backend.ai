package resolver

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/loginclienttypeapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/loginclienttype"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// loginClientTypeTypeName is the GraphQL type name of a login client type, the type name of its Relay id.
const loginClientTypeTypeName = "LoginClientType"

func loginClientTypeID(id uuid.UUID) entity.LoginClientTypeID {
	return entity.NewID[entity.LoginClientTypeKind](id)
}

func loginClientTypeIDs(ids []uuid.UUID) []entity.LoginClientTypeID {
	out := make([]entity.LoginClientTypeID, len(ids))
	for i, id := range ids {
		out[i] = loginClientTypeID(id)
	}
	return out
}

func loginClientTypeNode(v loginclienttype.LoginClientType) *gen.LoginClientType {
	return &gen.LoginClientType{
		ID:          compat.EncodeID(loginClientTypeTypeName, v.ID),
		EntityID:    v.ID.UUID(),
		Name:        v.Name,
		Description: v.Description,
		CreatedAt:   v.CreatedAt,
		UpdatedAt:   v.UpdatedAt,
	}
}

func loginClientTypePayload(res query.Partial[entity.LoginClientTypeID, loginclienttype.LoginClientType]) *gen.PartialBulkLoginClientTypePayload {
	out := &gen.PartialBulkLoginClientTypePayload{
		Successes: make([]*gen.LoginClientType, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, loginClientTypeNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: loginclienttypeapi.FailureMessage(f.Err)})
	}
	return out
}

func loginClientTypePage(res query.Result[loginclienttype.LoginClientType]) *gen.LoginClientTypePage {
	out := &gen.LoginClientTypePage{Items: make([]*gen.LoginClientType, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, loginClientTypeNode(v))
	}
	return out
}

// loginClientTypeUpdateInput converts an update input. A name that is nil or left out is
// omitted; a description left out is omitted and one sent as null is cleared.
func loginClientTypeUpdateInput(in gen.UpdateLoginClientTypeInput) loginclienttype.UpdateInput {
	var out loginclienttype.UpdateInput
	if in.Name != nil {
		out.Name = patch.Set(*in.Name)
	}
	if v, ok := in.Description.ValueOK(); ok {
		if v == nil {
			out.Description = patch.Null[string]()
		} else {
			out.Description = patch.Set(*v)
		}
	}
	return out
}

func loginClientTypeOrders(keys []*gen.LoginClientTypeOrderBy) []query.Order[loginclienttype.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[loginclienttype.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[loginclienttype.OrderField]{Field: loginclienttype.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[loginclienttype.OrderField]{Field: loginclienttype.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[loginclienttype.OrderField]{Field: loginclienttype.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

func loginClientTypeBaseFilter(f gen.LoginClientTypeFilter) (loginclienttype.Filter, error) {
	var out loginclienttype.Filter
	out.Name = stringFilter(f.Name)
	out.Description = stringFilter(f.Description)
	out.EntityID = uuidFilter(f.EntityID)
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	return out, nil
}

func loginClientTypeAdminFilter(f gen.AdminLoginClientTypeFilter) (loginclienttype.Filter, error) {
	out, err := loginClientTypeBaseFilter(gen.LoginClientTypeFilter{
		EntityID: f.EntityID, Name: f.Name, Description: f.Description, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
	if err != nil {
		return out, err
	}
	out.Labels = entityLabelRelationFilter(f.Labels)
	if out.And, err = loginClientTypeNestedFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = loginClientTypeNestedFilters(f.Or); err != nil {
		return out, err
	}
	out.Not, err = loginClientTypeNestedFilters(f.Not)
	return out, err
}

func loginClientTypeNestedFilters(list []*gen.AdminLoginClientTypeFilter) ([]loginclienttype.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]loginclienttype.Filter, len(list))
	for i, f := range list {
		c, err := loginClientTypeAdminFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// loginClientTypeNodes is the batch function of the LoginClientType loader: it reads the
// login client types of keys in one bulk get and answers one node per key, in the order of
// keys. One that is missing or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) loginClientTypeNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.LoginClientTypeID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, loginClientTypeID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.LoginClientTypes.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.LoginClientType, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = loginClientTypeNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}
