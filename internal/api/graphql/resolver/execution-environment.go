package resolver

import (
	"context"
	"encoding/json"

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
		ID:           compat.EncodeID(executionEnvironmentTypeName, v.ID),
		EntityID:     v.ID.UUID(),
		Name:         v.Name,
		Kind:         string(v.Kind),
		APIAddress:   v.APIAddress,
		CaBundle:     v.CABundle,
		Namespace:    v.Namespace,
		NodeLabelKey: v.NodeLabelKey,
		CreatedAt:    v.CreatedAt,
		UpdatedAt:    v.UpdatedAt,

		GpuDriver: v.GPUDriver, GpuDeviceClass: v.GPUDeviceClass, GpuMemoryCapacity: v.GPUMemoryCapacity,
		GpuModelAttribute: v.GPUModelAttribute, GpuGenerationAttribute: v.GPUGenerationAttribute, GpuUUIDAttribute: v.GPUUUIDAttribute,
		EntrypointImage: v.EntrypointImage, KernelServiceAccount: v.KernelServiceAccount,
		VolumePvcPrefix: v.VolumePVCPrefix, ClusterDomain: v.ClusterDomain, DisablePodGroups: v.DisablePodGroups,
		NetworkIsolation: v.NetworkIsolation, GatewayNamespace: v.GatewayNamespace,
	}
	if v.GPUDeviceAttributes != nil {
		out.GpuDeviceAttributes = v.GPUDeviceAttributes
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
	settings, err := executionEnvironmentSettings(in)
	if err != nil {
		return executionenvironment.CreateInput{}, err
	}
	return executionenvironment.CreateInput{
		Settings:     settings,
		Name:         in.Name,
		Kind:         executionenvironment.Kind(in.Kind),
		APIAddress:   in.APIAddress,
		CABundle:     in.CaBundle,
		CredentialID: executionEnvironmentCredentialID(in.CredentialID),
		Namespace:    in.Namespace,
		DataGID:      dataGID,
		NodeLabelKey: in.NodeLabelKey,
	}, nil
}

// executionEnvironmentUpdateInput converts an update input. A field that is nil or left out is
// omitted; the CA bundle and the data gid sent as null are cleared, and a null node label key is the default one. A data
// gid out of range is an error.
func executionEnvironmentUpdateInput(in gen.UpdateExecutionEnvironmentInput) (executionenvironment.UpdateInput, error) {
	out := executionenvironment.UpdateInput{
		APIAddress:   in.APIAddress,
		CredentialID: executionEnvironmentCredentialID(in.CredentialID),
		Namespace:    in.Namespace,
	}
	dataGID, err := executionEnvironmentGIDPatch(in.DataGid.ValueOK())
	if err != nil {
		return executionenvironment.UpdateInput{}, err
	}
	out.DataGID = dataGID
	out.CABundle = executionEnvironmentClearable(in.CaBundle.ValueOK())
	out.NodeLabelKey = executionEnvironmentClearable(in.NodeLabelKey.ValueOK())
	out.SettingsUpdate, err = executionEnvironmentSettingsUpdate(in)
	if err != nil {
		return executionenvironment.UpdateInput{}, err
	}
	return out, nil
}

// executionEnvironmentSettings reads the GPU and Pod settings of a create input.
func executionEnvironmentSettings(in gen.CreateExecutionEnvironmentInput) (executionenvironment.Settings, error) {
	s := executionenvironment.Settings{
		GPUDriver: in.GpuDriver, GPUDeviceClass: in.GpuDeviceClass, GPUMemoryCapacity: in.GpuMemoryCapacity,
		GPUModelAttribute: in.GpuModelAttribute, GPUGenerationAttribute: in.GpuGenerationAttribute, GPUUUIDAttribute: in.GpuUUIDAttribute,
		EntrypointImage: in.EntrypointImage, KernelServiceAccount: in.KernelServiceAccount,
		VolumePVCPrefix: in.VolumePvcPrefix, ClusterDomain: in.ClusterDomain, GatewayNamespace: in.GatewayNamespace,
	}
	if in.DisablePodGroups != nil {
		s.DisablePodGroups = *in.DisablePodGroups
	}
	s.NetworkIsolation = in.NetworkIsolation == nil || *in.NetworkIsolation
	var err error
	s.GPUDeviceAttributes, err = executionEnvironmentStringMap(errcode.Create, "gpuDeviceAttributes", in.GpuDeviceAttributes)
	return s, err
}

// executionEnvironmentSettingsUpdate reads the GPU and Pod settings of an update input.
func executionEnvironmentSettingsUpdate(in gen.UpdateExecutionEnvironmentInput) (executionenvironment.SettingsUpdate, error) {
	u := executionenvironment.SettingsUpdate{
		GPUDriver:              executionEnvironmentClearable(in.GpuDriver.ValueOK()),
		GPUDeviceClass:         executionEnvironmentClearable(in.GpuDeviceClass.ValueOK()),
		GPUMemoryCapacity:      executionEnvironmentClearable(in.GpuMemoryCapacity.ValueOK()),
		GPUModelAttribute:      executionEnvironmentClearable(in.GpuModelAttribute.ValueOK()),
		GPUGenerationAttribute: executionEnvironmentClearable(in.GpuGenerationAttribute.ValueOK()),
		GPUUUIDAttribute:       executionEnvironmentClearable(in.GpuUUIDAttribute.ValueOK()),
		EntrypointImage:        executionEnvironmentClearable(in.EntrypointImage.ValueOK()),
		KernelServiceAccount:   executionEnvironmentClearable(in.KernelServiceAccount.ValueOK()),
		VolumePVCPrefix:        executionEnvironmentClearable(in.VolumePvcPrefix.ValueOK()),
		ClusterDomain:          executionEnvironmentClearable(in.ClusterDomain.ValueOK()),
		DisablePodGroups:       in.DisablePodGroups,
		NetworkIsolation:       in.NetworkIsolation,
		GatewayNamespace:       executionEnvironmentClearable(in.GatewayNamespace.ValueOK()),
	}
	attributes, attributesSent := in.GpuDeviceAttributes.ValueOK()
	var err error
	u.GPUDeviceAttributes, err = executionEnvironmentMapPatch("gpuDeviceAttributes", attributes, attributesSent)
	return u, err
}

func executionEnvironmentMapPatch(field string, v any, sent bool) (patch.Value[map[string]string], error) {
	if !sent {
		return patch.Omit[map[string]string](), nil
	}
	if v == nil {
		return patch.Null[map[string]string](), nil
	}
	m, err := executionEnvironmentStringMap(errcode.Update, field, v)
	if err != nil {
		return patch.Omit[map[string]string](), err
	}
	if m == nil {
		m = map[string]string{}
	}
	return patch.Set(m), nil
}

// executionEnvironmentStringMap reads an object of strings from a JSON input value.
func executionEnvironmentStringMap(op errcode.Operation, field string, v any) (map[string]string, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, executionenvironment.StringMapInvalid(op, field)
	}
	return executionenvironment.ParseStringMap(op, field, raw)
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
