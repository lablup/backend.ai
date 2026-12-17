package resolver

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// executionEnvironmentTypeName is the GraphQL type name of an execution environment, the type
// name of its Relay id.
const executionEnvironmentTypeName = "ExecutionEnvironment"

func executionEnvironmentID(id uuid.UUID) entity.ExecutionEnvironmentID {
	return entity.NewID[entity.ExecutionEnvironmentKind](id)
}

func executionEnvironmentCredentialID(id *uuid.UUID) *entity.CredentialID {
	if id == nil {
		return nil
	}
	v := entity.NewID[entity.CredentialKind](*id)
	return &v
}

func executionEnvironmentGID(op errcode.Operation, v *int) (*int32, error) {
	if v == nil {
		return nil, nil
	}
	g, err := executionenvironment.DataGID(op, *v)
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func executionEnvironmentNode(v executionenvironment.ExecutionEnvironment) *gen.ExecutionEnvironment {
	out := &gen.ExecutionEnvironment{
		ID:              compat.EncodeID(executionEnvironmentTypeName, v.ID),
		EntityID:        v.ID.UUID(),
		Name:            v.Name,
		Kind:            string(v.Kind),
		APIAddress:      v.APIAddress,
		CaBundle:        v.CABundle,
		Namespace:       v.Namespace,
		ResourceGroupID: v.ResourceGroupID.UUID(),
		NodePoolLabel:   v.NodePoolLabel,
		CreatedAt:       v.CreatedAt,
		UpdatedAt:       v.UpdatedAt,
	}
	if v.CredentialID != nil {
		id := v.CredentialID.UUID()
		out.CredentialID = &id
	}
	if v.DataGID != nil {
		g := int(*v.DataGID)
		out.DataGid = &g
	}
	return out
}

func executionEnvironmentPage(res query.Result[executionenvironment.ExecutionEnvironment]) *gen.ExecutionEnvironmentPage {
	out := &gen.ExecutionEnvironmentPage{Items: make([]*gen.ExecutionEnvironment, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, executionEnvironmentNode(v))
	}
	return out
}

func executionEnvironmentCreateInput(in gen.CreateExecutionEnvironmentInput) (executionenvironment.CreateInput, error) {
	dataGID, err := executionEnvironmentGID(errcode.Create, in.DataGid)
	if err != nil {
		return executionenvironment.CreateInput{}, err
	}
	return executionenvironment.CreateInput{
		Name:            in.Name,
		Kind:            executionenvironment.Kind(in.Kind),
		APIAddress:      in.APIAddress,
		CABundle:        in.CaBundle,
		CredentialID:    executionEnvironmentCredentialID(in.CredentialID),
		Namespace:       in.Namespace,
		ResourceGroupID: entity.NewID[entity.ResourceGroupKind](in.ResourceGroupID),
		DataGID:         dataGID,
		NodePoolLabel:   in.NodePoolLabel,
	}, nil
}

// executionEnvironmentUpdateInput converts an update input. A field that is nil or left out is
// omitted; the CA bundle, the data gid and the node pool label sent as null are cleared. A data
// gid out of range is an error.
func executionEnvironmentUpdateInput(in gen.UpdateExecutionEnvironmentInput) (executionenvironment.UpdateInput, error) {
	out := executionenvironment.UpdateInput{
		APIAddress:   in.APIAddress,
		CredentialID: executionEnvironmentCredentialID(in.CredentialID),
		Namespace:    in.Namespace,
	}
	if in.ResourceGroupID != nil {
		g := entity.NewID[entity.ResourceGroupKind](*in.ResourceGroupID)
		out.ResourceGroupID = &g
	}
	dataGID, err := executionEnvironmentGIDPatch(in.DataGid.ValueOK())
	if err != nil {
		return executionenvironment.UpdateInput{}, err
	}
	out.DataGID = dataGID
	out.CABundle = executionEnvironmentClearable(in.CaBundle.ValueOK())
	out.NodePoolLabel = executionEnvironmentClearable(in.NodePoolLabel.ValueOK())
	return out, nil
}

func executionEnvironmentGIDPatch(v *int, sent bool) (patch.Value[int32], error) {
	switch {
	case !sent:
		return patch.Omit[int32](), nil
	case v == nil:
		return patch.Null[int32](), nil
	default:
		g, err := executionenvironment.DataGID(errcode.Update, *v)
		if err != nil {
			return patch.Omit[int32](), err
		}
		return patch.Set(g), nil
	}
}

func executionEnvironmentClearable(v *string, sent bool) patch.Value[string] {
	switch {
	case !sent:
		return patch.Omit[string]()
	case v == nil:
		return patch.Null[string]()
	default:
		return patch.Set(*v)
	}
}

func executionEnvironmentOrders(keys []*gen.ExecutionEnvironmentOrderBy) []query.Order[executionenvironment.OrderField] {
	out := make([]query.Order[executionenvironment.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[executionenvironment.OrderField]{Field: executionenvironment.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[executionenvironment.OrderField]{Field: executionenvironment.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[executionenvironment.OrderField]{Field: executionenvironment.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

func executionEnvironmentBaseFilter(f gen.ExecutionEnvironmentFilter) executionenvironment.Filter {
	var out executionenvironment.Filter
	out.Name = stringFilter(f.Name)
	out.Kind = stringFilter(f.Kind)
	out.Namespace = stringFilter(f.Namespace)
	out.EntityID = uuidFilter(f.EntityID)
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	return out
}

func executionEnvironmentAdminFilter(f gen.AdminExecutionEnvironmentFilter) executionenvironment.Filter {
	out := executionEnvironmentBaseFilter(gen.ExecutionEnvironmentFilter{
		EntityID: f.EntityID, Name: f.Name, Kind: f.Kind, Namespace: f.Namespace, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
	out.And = executionEnvironmentNestedFilters(f.And)
	out.Or = executionEnvironmentNestedFilters(f.Or)
	out.Not = executionEnvironmentNestedFilters(f.Not)
	return out
}

func executionEnvironmentNestedFilters(list []*gen.AdminExecutionEnvironmentFilter) []executionenvironment.Filter {
	if list == nil {
		return nil
	}
	out := make([]executionenvironment.Filter, len(list))
	for i, f := range list {
		out[i] = executionEnvironmentAdminFilter(*f)
	}
	return out
}

// executionEnvironmentNodes is the batch function of the ExecutionEnvironment loader: it reads
// the execution environments of keys in one bulk get and answers one node per key, in the order
// of keys. One that is missing or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) executionEnvironmentNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.ExecutionEnvironmentID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, executionEnvironmentID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.ExecutionEnvironments.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.ExecutionEnvironment, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = executionEnvironmentNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}
