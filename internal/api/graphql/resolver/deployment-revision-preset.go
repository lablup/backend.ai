package resolver

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/deploymentrevisionpresetapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// deploymentRevisionPresetTypeName is the GraphQL type name of a deployment revision preset,
// the type name of its Relay id.
const deploymentRevisionPresetTypeName = "DeploymentRevisionPreset"

// The type names of the entities a preset refers to, as their node loaders are keyed.
const (
	presetRuntimeVariantTypeName = "RuntimeVariant"
	presetImageTypeName          = "Image"
)

func deploymentRevisionPresetID(id uuid.UUID) entity.DeploymentPresetID {
	return entity.NewID[entity.DeploymentPresetKind](id)
}

func deploymentRevisionPresetIDs(ids []uuid.UUID) []entity.DeploymentPresetID {
	out := make([]entity.DeploymentPresetID, len(ids))
	for i, id := range ids {
		out[i] = deploymentRevisionPresetID(id)
	}
	return out
}

func presetClusterMode(m deploymentrevisionpreset.ClusterMode) gen.ClusterMode {
	if m == deploymentrevisionpreset.ClusterMultiNode {
		return gen.ClusterModeMultiNode
	}
	return gen.ClusterModeSingleNode
}

func presetDomainClusterMode(m gen.ClusterMode) deploymentrevisionpreset.ClusterMode {
	if m == gen.ClusterModeMultiNode {
		return deploymentrevisionpreset.ClusterMultiNode
	}
	return deploymentrevisionpreset.ClusterSingleNode
}

// presetJSON returns a stored JSON value as the value of the scalar: an empty value is an empty
// object.
func presetJSON(b json.RawMessage) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage(`{}`)
	}
	return b
}

func deploymentRevisionPresetNode(v deploymentrevisionpreset.Preset) *gen.DeploymentRevisionPreset {
	out := &gen.DeploymentRevisionPreset{
		ID:               compat.EncodeID(deploymentRevisionPresetTypeName, v.ID),
		EntityID:         v.ID.UUID(),
		RuntimeVariantID: v.RuntimeVariantID.UUID(),
		Name:             v.Name,
		Description:      v.Description,
		Rank:             int(v.Rank),
		ImageID:          v.ImageID.UUID(),
		ClusterMode:      presetClusterMode(v.ClusterMode),
		ClusterSize:      int(v.ClusterSize),
		ResourceOpts:     presetJSON(v.ResourceOpts),
		ResourceSlots:    make([]*gen.ResourceSlotQuantity, len(v.Slots)),
		StartupCommand:   v.StartupCommand,
		BootstrapScript:  v.BootstrapScript,
		Environ:          presetJSON(v.Environ),
		PresetValues:     make([]*gen.RuntimeVariantPresetValue, len(v.Values)),
		DeploymentDefaults: &gen.PresetDeploymentDefaults{
			IngressFrontends: presetFrontendNodes(v.Defaults.IngressFrontends),
			ReplicaCount:     int(v.Defaults.ReplicaCount),
			Strategy:         v.Defaults.Strategy,
			StrategySettings: presetJSON(v.Defaults.StrategySettings),
		},
		CreatedAt: v.CreatedAt,
		UpdatedAt: v.UpdatedAt,
	}
	if len(v.ModelDefinition) > 0 {
		out.ModelDefinition = v.ModelDefinition
	}
	if v.Defaults.RevisionHistoryLimit != nil {
		n := int(*v.Defaults.RevisionHistoryLimit)
		out.DeploymentDefaults.RevisionHistoryLimit = &n
	}
	for i, s := range v.Slots {
		out.ResourceSlots[i] = &gen.ResourceSlotQuantity{SlotName: s.Name, Quantity: scalar.Decimal(s.Quantity)}
	}
	for i, p := range v.Values {
		out.PresetValues[i] = &gen.RuntimeVariantPresetValue{RuntimeVariantPresetID: p.RuntimeVariantPresetID.UUID(), Value: p.Value}
	}
	return out
}

func deploymentRevisionPresetPayload(res query.Partial[entity.DeploymentPresetID, deploymentrevisionpreset.Preset]) *gen.PartialBulkDeploymentRevisionPresetPayload {
	out := &gen.PartialBulkDeploymentRevisionPresetPayload{
		Successes: make([]*gen.DeploymentRevisionPreset, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, deploymentRevisionPresetNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: deploymentrevisionpresetapi.FailureMessage(f.Err)})
	}
	return out
}

func deploymentRevisionPresetPage(res query.Result[deploymentrevisionpreset.Preset]) *gen.DeploymentRevisionPresetPage {
	out := &gen.DeploymentRevisionPresetPage{Items: make([]*gen.DeploymentRevisionPreset, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, deploymentRevisionPresetNode(v))
	}
	return out
}

func presetInvalid(msg string) error {
	return errcode.NewEntity(deploymentrevisionpreset.Type(), errcode.Update, errcode.InvalidInput).WithMsg(msg)
}

func presetEncode(field string, v interface{}) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, presetInvalid(field + " is not JSON")
	}
	return b, nil
}

func presetSlots(in []*gen.ResourceSlotQuantityInput) []deploymentrevisionpreset.Slot {
	if in == nil {
		return nil
	}
	out := make([]deploymentrevisionpreset.Slot, len(in))
	for i, s := range in {
		out[i] = deploymentrevisionpreset.Slot{Name: s.SlotName, Quantity: string(s.Quantity)}
	}
	return out
}

func presetValues(in []*gen.RuntimeVariantPresetValueInput) []deploymentrevisionpreset.Value {
	if in == nil {
		return nil
	}
	out := make([]deploymentrevisionpreset.Value, len(in))
	for i, v := range in {
		out[i] = deploymentrevisionpreset.Value{RuntimeVariantPresetID: entity.NewID[entity.RuntimeVariantPresetKind](v.RuntimeVariantPresetID), Value: v.Value}
	}
	return out
}

// presetFrontends converts the list of a preset input, keeping nil and empty apart.
func presetFrontends(in []*gen.PresetIngressFrontendInput) []deploymentrevisionpreset.IngressFrontend {
	if in == nil {
		return nil
	}
	out := make([]deploymentrevisionpreset.IngressFrontend, len(in))
	for i, f := range in {
		out[i] = deploymentrevisionpreset.IngressFrontend{
			TargetPort: int32Of(f.TargetPort), GroupID: entity.NewID[ingressgatewaygroupentity.Kind](f.IngressGatewayGroupID),
		}
	}
	return out
}

func presetFrontendNodes(in []deploymentrevisionpreset.IngressFrontend) []*gen.PresetIngressFrontend {
	if in == nil {
		return nil
	}
	out := make([]*gen.PresetIngressFrontend, len(in))
	for i, f := range in {
		out[i] = &gen.PresetIngressFrontend{IngressGatewayGroupID: f.GroupID.UUID()}
		if f.TargetPort != nil {
			port := int(*f.TargetPort)
			out[i].TargetPort = &port
		}
	}
	return out
}

func int32Of(n *int) *int32 {
	if n == nil {
		return nil
	}
	v := int32(*n)
	return &v
}

func deploymentRevisionPresetCreateInput(in gen.CreateDeploymentRevisionPresetInput) (deploymentrevisionpreset.CreateInput, error) {
	out := deploymentrevisionpreset.CreateInput{
		RuntimeVariantID: entity.NewID[entity.RuntimeVariantKind](in.RuntimeVariantID), Name: in.Name, Description: in.Description,
		ImageID: entity.NewID[entity.ImageKind](in.ImageID), ClusterSize: int32Of(in.ClusterSize), StartupCommand: in.StartupCommand,
		BootstrapScript: in.BootstrapScript, Slots: presetSlots(in.ResourceSlots), Values: presetValues(in.PresetValues),
	}
	if in.ClusterMode != nil {
		m := presetDomainClusterMode(*in.ClusterMode)
		out.ClusterMode = &m
	}
	var err error
	if out.ResourceOpts, err = presetEncode("resourceOpts", in.ResourceOpts); err != nil {
		return out, err
	}
	if out.Environ, err = presetEncode("environ", in.Environ); err != nil {
		return out, err
	}
	if out.ModelDefinition, err = presetEncode("modelDefinition", in.ModelDefinition); err != nil {
		return out, err
	}
	if d := in.DeploymentDefaults; d != nil {
		out.Defaults.IngressFrontends = presetFrontends(d.IngressFrontends)
		out.Defaults.ReplicaCount = int32Of(d.ReplicaCount)
		out.Defaults.RevisionHistoryLimit = int32Of(d.RevisionHistoryLimit)
		out.Defaults.Strategy = d.Strategy
		if out.Defaults.StrategySettings, err = presetEncode("strategySettings", d.StrategySettings); err != nil {
			return out, err
		}
	}
	return out, nil
}

// presetOmittable turns a nullable input into a patch: left out is omitted, null is cleared.
func presetOmittable[T any](v interface{ ValueOK() (*T, bool) }) patch.Value[T] {
	p, ok := v.ValueOK()
	switch {
	case !ok:
		return patch.Value[T]{}
	case p == nil:
		return patch.Null[T]()
	}
	return patch.Set(*p)
}

func deploymentRevisionPresetUpdateInput(in gen.UpdateDeploymentRevisionPresetInput) (deploymentrevisionpreset.UpdateInput, error) {
	out := deploymentrevisionpreset.UpdateInput{
		Name: in.Name, Rank: int32Of(in.Rank), Description: presetOmittable[string](in.Description),
		ClusterSize: int32Of(in.ClusterSize), StartupCommand: presetOmittable[string](in.StartupCommand),
		BootstrapScript: presetOmittable[string](in.BootstrapScript), Slots: presetSlots(in.ResourceSlots), Values: presetValues(in.PresetValues),
	}
	if in.ImageID != nil {
		id := entity.NewID[entity.ImageKind](*in.ImageID)
		out.ImageID = &id
	}
	if in.ClusterMode != nil {
		m := presetDomainClusterMode(*in.ClusterMode)
		out.ClusterMode = &m
	}
	var err error
	if out.ResourceOpts, err = presetEncode("resourceOpts", in.ResourceOpts); err != nil {
		return out, err
	}
	if out.Environ, err = presetEncode("environ", in.Environ); err != nil {
		return out, err
	}
	if md, ok := in.ModelDefinition.ValueOK(); ok {
		if md == nil {
			out.ModelDefinition = patch.Null[json.RawMessage]()
		} else {
			b, err := presetEncode("modelDefinition", md)
			if err != nil {
				return out, err
			}
			out.ModelDefinition = patch.Set(b)
		}
	}
	if d := in.DeploymentDefaults; d != nil {
		if list, ok := d.IngressFrontends.ValueOK(); ok {
			if list == nil {
				out.Defaults.IngressFrontends = patch.Null[[]deploymentrevisionpreset.IngressFrontend]()
			} else {
				out.Defaults.IngressFrontends = patch.Set(presetFrontends(list))
			}
		}
		out.Defaults.ReplicaCount = int32Of(d.ReplicaCount)
		out.Defaults.Strategy = d.Strategy
		if limit, ok := d.RevisionHistoryLimit.ValueOK(); ok {
			if limit == nil {
				out.Defaults.RevisionHistoryLimit = patch.Null[int32]()
			} else {
				out.Defaults.RevisionHistoryLimit = patch.Set(int32(*limit))
			}
		}
		if out.Defaults.StrategySettings, err = presetEncode("strategySettings", d.StrategySettings); err != nil {
			return out, err
		}
	}
	return out, nil
}

func deploymentRevisionPresetOrders(keys []*gen.DeploymentRevisionPresetOrderBy) []query.Order[deploymentrevisionpreset.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[deploymentrevisionpreset.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[deploymentrevisionpreset.OrderField]{Field: deploymentrevisionpreset.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[deploymentrevisionpreset.OrderField]{Field: deploymentrevisionpreset.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[deploymentrevisionpreset.OrderField]{Field: deploymentrevisionpreset.OrderName, Direction: orderDirection(*k.Name)})
		case k.Rank != nil:
			out = append(out, query.Order[deploymentrevisionpreset.OrderField]{Field: deploymentrevisionpreset.OrderRank, Direction: orderDirection(*k.Rank)})
		}
	}
	return out
}

func deploymentRevisionPresetBaseFilter(f gen.DeploymentRevisionPresetFilter) deploymentrevisionpreset.Filter {
	return deploymentrevisionpreset.Filter{
		EntityID: uuidFilter(f.EntityID), RuntimeVariantID: uuidFilter(f.RuntimeVariantID), ImageID: uuidFilter(f.ImageID),
		Name: stringFilter(f.Name), Description: stringFilter(f.Description), Strategy: stringFilter(f.Strategy),
		ReplicaCount: intFilter(f.ReplicaCount),
		CreatedAt:    timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
}

func deploymentRevisionPresetAdminFilter(f gen.AdminDeploymentRevisionPresetFilter) deploymentrevisionpreset.Filter {
	out := deploymentRevisionPresetBaseFilter(gen.DeploymentRevisionPresetFilter{
		EntityID: f.EntityID, RuntimeVariantID: f.RuntimeVariantID, ImageID: f.ImageID, Name: f.Name, Description: f.Description,
		Strategy: f.Strategy, ReplicaCount: f.ReplicaCount, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.And = deploymentRevisionPresetNestedFilters(f.And)
	out.Or = deploymentRevisionPresetNestedFilters(f.Or)
	out.Not = deploymentRevisionPresetNestedFilters(f.Not)
	return out
}

func deploymentRevisionPresetNestedFilters(list []*gen.AdminDeploymentRevisionPresetFilter) []deploymentrevisionpreset.Filter {
	if list == nil {
		return nil
	}
	out := make([]deploymentrevisionpreset.Filter, len(list))
	for i, f := range list {
		out[i] = deploymentRevisionPresetAdminFilter(*f)
	}
	return out
}

// deploymentRevisionPresetNodes is the batch function of the DeploymentRevisionPreset loader:
// it reads the presets of keys in one bulk get and answers one node per key, in the order of
// keys. One that is missing or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) deploymentRevisionPresetNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.DeploymentPresetID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, deploymentRevisionPresetID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.DeploymentRevisionPresets.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.DeploymentRevisionPreset, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = deploymentRevisionPresetNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// presetRelationNode loads the node of an entity a preset refers to through the node loader of
// its type. A type with no loader, and a node the caller cannot read, is nil.
func (r *Resolver) presetRelationNode(ctx context.Context, typeName string, id uuid.UUID) (gen.Node, error) {
	loader, ok := r.loadersOf(ctx).nodes[typeName]
	if !ok {
		return nil, nil
	}
	return loader.Load(ctx, nodeKey{First: id})
}
