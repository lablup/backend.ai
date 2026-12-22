package resolver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/runtimevariantapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
)

// runtimeVariantResolvers is the part of the Resolver the RuntimeVariant and
// RuntimeVariantPreset resolvers read: their Ops fields and, in addNodeLoaders, their node
// loaders.
type runtimeVariantResolvers struct {
	// RuntimeVariants runs the operations of the RuntimeVariant.
	RuntimeVariants runtimevariantapi.VariantOps
	// RuntimeVariantPresets runs the operations of the RuntimeVariantPreset.
	RuntimeVariantPresets runtimevariantapi.PresetOps
}

func (*runtimeVariantResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[runtimeVariantTypeName] = dataloadgen.NewLoader(r.runtimeVariantNodes, opts...)
	nodes[runtimeVariantPresetTypeName] = dataloadgen.NewLoader(r.runtimeVariantPresetNodes, opts...)
}

// UseRuntimeVariants gives the resolver the Ops of the RuntimeVariants.
func (r *Resolver) UseRuntimeVariants(ops runtimevariantapi.VariantOps) { r.RuntimeVariants = ops }

// UseRuntimeVariantPresets gives the resolver the Ops of the RuntimeVariantPresets.
func (r *Resolver) UseRuntimeVariantPresets(ops runtimevariantapi.PresetOps) {
	r.RuntimeVariantPresets = ops
}

// The GraphQL type names of the runtime variant and its preset, the type names of their Relay ids.
const (
	runtimeVariantTypeName       = "RuntimeVariant"
	runtimeVariantPresetTypeName = "RuntimeVariantPreset"
)

func runtimeVariantID(id uuid.UUID) entity.RuntimeVariantID {
	return entity.NewID[entity.RuntimeVariantKind](id)
}

func runtimeVariantIDs(ids []uuid.UUID) []entity.RuntimeVariantID {
	out := make([]entity.RuntimeVariantID, len(ids))
	for i, id := range ids {
		out[i] = runtimeVariantID(id)
	}
	return out
}

func runtimeVariantPresetID(id uuid.UUID) entity.RuntimeVariantPresetID {
	return entity.NewID[entity.RuntimeVariantPresetKind](id)
}

func runtimeVariantPresetIDs(ids []uuid.UUID) []entity.RuntimeVariantPresetID {
	out := make([]entity.RuntimeVariantPresetID, len(ids))
	for i, id := range ids {
		out[i] = runtimeVariantPresetID(id)
	}
	return out
}

// jsonAny reads a JSON column as the value of a field; a column that is NULL is nil.
func jsonAny(raw []byte) any {
	if raw == nil {
		return nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	return v
}

func metricsEndpointInput(m *gen.RuntimeVariantMetricsEndpointInput) *metricsendpoint.Endpoint {
	if m == nil {
		return nil
	}
	out := runtimevariantapi.MetricsEndpoint(m.Port, m.Path)
	return &out
}

func runtimeVariantNode(v runtimevariant.Variant) *gen.RuntimeVariant {
	out := &gen.RuntimeVariant{
		ID:                      compat.EncodeID(runtimeVariantTypeName, v.ID),
		EntityID:                v.ID.UUID(),
		Name:                    v.Name,
		Description:             v.Description,
		ReadsVfolderConfigFiles: v.ReadsVfolderConfigFiles,
		DefaultModelDefinition:  jsonAny(v.DefaultModelDefinition),
		CreatedAt:               v.CreatedAt,
		UpdatedAt:               v.UpdatedAt,
	}
	if m := v.MetricsEndpoint; m != nil {
		out.MetricsEndpoint = &gen.RuntimeVariantMetricsEndpoint{Port: int(m.Port), Path: m.Path}
	}
	return out
}

func runtimeVariantPresetNode(v runtimevariant.Preset) *gen.RuntimeVariantPreset {
	return &gen.RuntimeVariantPreset{
		ID:                compat.EncodeID(runtimeVariantPresetTypeName, v.ID),
		EntityID:          v.ID.UUID(),
		RuntimeVariantID:  v.RuntimeVariantID.UUID(),
		Name:              v.Name,
		Description:       v.Description,
		Category:          v.Category,
		DisplayName:       v.DisplayName,
		Rank:              int(v.Rank),
		PresetTarget:      gen.PresetTarget(strings.ToUpper(string(v.Target))),
		ValueType:         gen.PresetValueType(strings.ToUpper(string(v.ValueType))),
		DefaultValue:      v.DefaultValue,
		Key:               v.Key,
		Required:          v.Required,
		AddedVersion:      v.AddedVersion,
		DeprecatedVersion: v.DeprecatedVersion,
		UIOption:          jsonAny(v.UIOption),
		CreatedAt:         v.CreatedAt,
		UpdatedAt:         v.UpdatedAt,
	}
}

func runtimeVariantPage(res query.Result[runtimevariant.Variant]) *gen.RuntimeVariantPage {
	out := &gen.RuntimeVariantPage{Items: make([]*gen.RuntimeVariant, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, runtimeVariantNode(v))
	}
	return out
}

func runtimeVariantPresetPage(res query.Result[runtimevariant.Preset]) *gen.RuntimeVariantPresetPage {
	out := &gen.RuntimeVariantPresetPage{Items: make([]*gen.RuntimeVariantPreset, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, runtimeVariantPresetNode(v))
	}
	return out
}

func runtimeVariantPayload(res query.Partial[entity.RuntimeVariantID, runtimevariant.Variant]) *gen.PartialBulkRuntimeVariantPayload {
	out := &gen.PartialBulkRuntimeVariantPayload{
		Successes: make([]*gen.RuntimeVariant, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, runtimeVariantNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: runtimevariantapi.FailureMessage(f.Err)})
	}
	return out
}

func runtimeVariantPresetPayload(res query.Partial[entity.RuntimeVariantPresetID, runtimevariant.Preset]) *gen.PartialBulkRuntimeVariantPresetPayload {
	out := &gen.PartialBulkRuntimeVariantPresetPayload{
		Successes: make([]*gen.RuntimeVariantPreset, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, runtimeVariantPresetNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: runtimevariantapi.FailureMessage(f.Err)})
	}
	return out
}

func runtimeVariantUpdateInput(in gen.UpdateRuntimeVariantInput) runtimevariant.VariantUpdateInput {
	var out runtimevariant.VariantUpdateInput
	if in.Name != nil {
		out.Name = patch.Set(*in.Name)
	}
	if v, ok := in.Description.ValueOK(); ok {
		out.Description = nullable(v)
	}
	if v, ok := in.MetricsEndpoint.ValueOK(); ok {
		if m := metricsEndpointInput(v); m != nil {
			out.MetricsEndpoint = patch.Set(*m)
		} else {
			out.MetricsEndpoint = patch.Null[metricsendpoint.Endpoint]()
		}
	}
	return out
}

// presetUIOption converts the value of the uiOption argument to the JSON the domain checks.
func presetUIOption(op errcode.Operation, v any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, runtimevariantapi.InvalidInput(op, "uiOption is not JSON")
	}
	return raw, nil
}

func runtimeVariantPresetCreateInput(in gen.CreateRuntimeVariantPresetInput) (runtimevariant.PresetCreateInput, error) {
	out := runtimevariant.PresetCreateInput{
		RuntimeVariantID: runtimeVariantID(in.RuntimeVariantID), Name: in.Name, Description: in.Description,
		Category: in.Category, DisplayName: in.DisplayName,
		Target:       runtimevariant.PresetTarget(strings.ToLower(string(in.PresetTarget))),
		ValueType:    runtimevariant.PresetValueType(strings.ToLower(string(in.ValueType))),
		DefaultValue: in.DefaultValue, Key: in.Key, AddedVersion: in.AddedVersion, DeprecatedVersion: in.DeprecatedVersion,
	}
	if in.Required != nil {
		out.Required = *in.Required
	}
	if in.UIOption != nil {
		raw, err := presetUIOption(errcode.Create, in.UIOption)
		if err != nil {
			return out, err
		}
		out.UIOption = raw
	}
	return out, nil
}

// runtimeVariantPresetUpdateInput converts an update input. A field that is nil or left out is
// omitted; a description, a category, a display name, a default value, a version and the ui
// option sent as null are cleared.
func runtimeVariantPresetUpdateInput(in gen.UpdateRuntimeVariantPresetInput) (runtimevariant.PresetUpdateInput, error) {
	var out runtimevariant.PresetUpdateInput
	if in.Name != nil {
		out.Name = patch.Set(*in.Name)
	}
	if in.Key != nil {
		out.Key = patch.Set(*in.Key)
	}
	if in.Rank != nil {
		out.Rank = patch.Set(*in.Rank)
	}
	if in.Required != nil {
		out.Required = patch.Set(*in.Required)
	}
	if in.PresetTarget != nil {
		out.Target = patch.Set(runtimevariant.PresetTarget(strings.ToLower(string(*in.PresetTarget))))
	}
	if in.ValueType != nil {
		out.ValueType = patch.Set(runtimevariant.PresetValueType(strings.ToLower(string(*in.ValueType))))
	}
	for _, m := range []struct {
		dst *patch.Value[string]
		src interface{ ValueOK() (*string, bool) }
	}{
		{&out.Description, in.Description}, {&out.Category, in.Category}, {&out.DisplayName, in.DisplayName},
		{&out.DefaultValue, in.DefaultValue}, {&out.AddedVersion, in.AddedVersion}, {&out.DeprecatedVersion, in.DeprecatedVersion},
	} {
		if v, ok := m.src.ValueOK(); ok {
			*m.dst = nullable(v)
		}
	}
	if v, ok := in.UIOption.ValueOK(); ok {
		if v == nil {
			out.UIOption = patch.Null[json.RawMessage]()
		} else {
			raw, err := presetUIOption(errcode.Update, v)
			if err != nil {
				return out, err
			}
			out.UIOption = patch.Set(raw)
		}
	}
	return out, nil
}

func runtimeVariantOrders(keys []*gen.RuntimeVariantOrderBy) []query.Order[runtimevariant.VariantOrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[runtimevariant.VariantOrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field runtimevariant.VariantOrderField
			dir   *gen.OrderDirection
		}{
			{runtimevariant.VariantOrderCreatedAt, k.CreatedAt}, {runtimevariant.VariantOrderUpdatedAt, k.UpdatedAt},
			{runtimevariant.VariantOrderName, k.Name},
		} {
			if e.dir != nil {
				out = append(out, query.Order[runtimevariant.VariantOrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func runtimeVariantPresetOrders(keys []*gen.RuntimeVariantPresetOrderBy) []query.Order[runtimevariant.PresetOrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[runtimevariant.PresetOrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field runtimevariant.PresetOrderField
			dir   *gen.OrderDirection
		}{
			{runtimevariant.PresetOrderCreatedAt, k.CreatedAt}, {runtimevariant.PresetOrderUpdatedAt, k.UpdatedAt},
			{runtimevariant.PresetOrderName, k.Name}, {runtimevariant.PresetOrderRank, k.Rank},
			{runtimevariant.PresetOrderAddedVersion, k.AddedVersion}, {runtimevariant.PresetOrderDeprecatedVersion, k.DeprecatedVersion},
		} {
			if e.dir != nil {
				out = append(out, query.Order[runtimevariant.PresetOrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func runtimeVariantBaseFilter(f gen.RuntimeVariantFilter) runtimevariant.VariantFilter {
	return runtimevariant.VariantFilter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), Description: stringFilter(f.Description),
		ReadsVfolderConfigFiles: f.ReadsVfolderConfigFiles, CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
}

func runtimeVariantAdminFilter(f gen.AdminRuntimeVariantFilter) runtimevariant.VariantFilter {
	out := runtimeVariantBaseFilter(gen.RuntimeVariantFilter{
		EntityID: f.EntityID, Name: f.Name, Description: f.Description, ReadsVfolderConfigFiles: f.ReadsVfolderConfigFiles,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	if f.Presets != nil {
		rel := runtimevariant.PresetRelationFilter{Exists: f.Presets.Exists}
		for _, m := range []struct {
			dst **runtimevariant.PresetFilter
			src *gen.RuntimeVariantPresetFilter
		}{{&rel.Some, f.Presets.Some}, {&rel.Every, f.Presets.Every}, {&rel.None, f.Presets.None}} {
			if m.src != nil {
				c := runtimeVariantPresetBaseFilter(*m.src)
				*m.dst = &c
			}
		}
		out.Presets = &rel
	}
	for _, m := range []struct {
		dst *[]runtimevariant.VariantFilter
		src []*gen.AdminRuntimeVariantFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		if m.src == nil {
			continue
		}
		list := make([]runtimevariant.VariantFilter, len(m.src))
		for i, n := range m.src {
			list[i] = runtimeVariantAdminFilter(*n)
		}
		*m.dst = list
	}
	return out
}

func runtimeVariantPresetBaseFilter(f gen.RuntimeVariantPresetFilter) runtimevariant.PresetFilter {
	out := runtimevariant.PresetFilter{
		EntityID: uuidFilter(f.EntityID), RuntimeVariantID: uuidFilter(f.RuntimeVariantID), Name: stringFilter(f.Name),
		Category: stringFilter(f.Category), Key: stringFilter(f.Key), Required: f.Required, RuntimeVersion: f.RuntimeVersion,
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	if t := f.PresetTarget; t != nil {
		out.Target = enumFilter[gen.PresetTarget, runtimevariant.PresetTarget](t.Equals, t.NotEquals, t.In, t.NotIn)
	}
	if t := f.ValueType; t != nil {
		out.ValueType = enumFilter[gen.PresetValueType, runtimevariant.PresetValueType](t.Equals, t.NotEquals, t.In, t.NotIn)
	}
	return out
}

func runtimeVariantPresetAdminFilter(f gen.AdminRuntimeVariantPresetFilter) runtimevariant.PresetFilter {
	out := runtimeVariantPresetBaseFilter(gen.RuntimeVariantPresetFilter{
		EntityID: f.EntityID, RuntimeVariantID: f.RuntimeVariantID, Name: f.Name, Category: f.Category, Key: f.Key,
		PresetTarget: f.PresetTarget, ValueType: f.ValueType, Required: f.Required, RuntimeVersion: f.RuntimeVersion,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	for _, m := range []struct {
		dst *[]runtimevariant.PresetFilter
		src []*gen.AdminRuntimeVariantPresetFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		if m.src == nil {
			continue
		}
		list := make([]runtimevariant.PresetFilter, len(m.src))
		for i, n := range m.src {
			list[i] = runtimeVariantPresetAdminFilter(*n)
		}
		*m.dst = list
	}
	return out
}

// runtimeVariantNodes is the batch function of the RuntimeVariant loader: it reads the runtime
// variants of keys in one bulk get and answers one node per key, in the order of keys. One that
// is missing or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) runtimeVariantNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.RuntimeVariantID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, runtimeVariantID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.RuntimeVariants.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.RuntimeVariant, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = runtimeVariantNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// runtimeVariantPresetNodes is the batch function of the RuntimeVariantPreset loader, as
// runtimeVariantNodes.
func (r *Resolver) runtimeVariantPresetNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.RuntimeVariantPresetID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, runtimeVariantPresetID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.RuntimeVariantPresets.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.RuntimeVariantPreset, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = runtimeVariantPresetNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}
