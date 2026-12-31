package deploymentrevisionpresetsrest

import (
	"context"
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/deploymentrevisionpresetapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/deploymentrevisionpresets/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops deploymentrevisionpresetapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops deploymentrevisionpresetapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminCreateDeploymentRevisionPreset creates a deployment revision preset.
func (h *Handler) AdminCreateDeploymentRevisionPreset(ctx context.Context, req gen.AdminCreateDeploymentRevisionPresetRequestObject) (gen.AdminCreateDeploymentRevisionPresetResponseObject, error) {
	in, err := createInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateDeploymentRevisionPreset201JSONResponse(response(v)), nil
}

// GetDeploymentRevisionPreset reads one deployment revision preset.
func (h *Handler) GetDeploymentRevisionPreset(ctx context.Context, req gen.GetDeploymentRevisionPresetRequestObject) (gen.GetDeploymentRevisionPresetResponseObject, error) {
	v, err := h.ops.Get(ctx, presetID(req.DeploymentRevisionPresetId))
	if err != nil {
		return nil, err
	}
	return gen.GetDeploymentRevisionPreset200JSONResponse(response(v)), nil
}

// PublicSearchDeploymentRevisionPresets reads one page of presets for any account.
func (h *Handler) PublicSearchDeploymentRevisionPresets(ctx context.Context, req gen.PublicSearchDeploymentRevisionPresetsRequestObject) (gen.PublicSearchDeploymentRevisionPresetsResponseObject, error) {
	var in deploymentrevisionpreset.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in.Page, err = (pageinput.Args{Limit: b.Limit, Offset: b.Offset}).Page(); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = baseFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.PublicSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.PublicSearchDeploymentRevisionPresets200JSONResponse(pageOf(res)), nil
}

// AdminSearchDeploymentRevisionPresets reads one page of presets.
func (h *Handler) AdminSearchDeploymentRevisionPresets(ctx context.Context, req gen.AdminSearchDeploymentRevisionPresetsRequestObject) (gen.AdminSearchDeploymentRevisionPresetsResponseObject, error) {
	var in deploymentrevisionpreset.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in.Page, err = (pageinput.Args{Limit: b.Limit, Offset: b.Offset}).Page(); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchDeploymentRevisionPresets200JSONResponse(pageOf(res)), nil
}

// UpdateDeploymentRevisionPreset changes the fields sent.
func (h *Handler) UpdateDeploymentRevisionPreset(ctx context.Context, req gen.UpdateDeploymentRevisionPresetRequestObject) (gen.UpdateDeploymentRevisionPresetResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, presetID(req.DeploymentRevisionPresetId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateDeploymentRevisionPreset200JSONResponse(response(v)), nil
}

// PurgeDeploymentRevisionPreset deletes a preset.
func (h *Handler) PurgeDeploymentRevisionPreset(ctx context.Context, req gen.PurgeDeploymentRevisionPresetRequestObject) (gen.PurgeDeploymentRevisionPresetResponseObject, error) {
	v, err := h.ops.Purge(ctx, presetID(req.DeploymentRevisionPresetId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeDeploymentRevisionPreset200JSONResponse(response(v)), nil
}

// PartialBulkUpdateDeploymentRevisionPreset updates each preset of the items.
func (h *Handler) PartialBulkUpdateDeploymentRevisionPreset(ctx context.Context, req gen.PartialBulkUpdateDeploymentRevisionPresetRequestObject) (gen.PartialBulkUpdateDeploymentRevisionPresetResponseObject, error) {
	items := make([]deploymentrevisionpreset.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = deploymentrevisionpreset.UpdateItem{ID: presetID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateDeploymentRevisionPreset200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeDeploymentRevisionPreset deletes each preset of the ids.
func (h *Handler) PartialBulkPurgeDeploymentRevisionPreset(ctx context.Context, req gen.PartialBulkPurgeDeploymentRevisionPresetRequestObject) (gen.PartialBulkPurgeDeploymentRevisionPresetResponseObject, error) {
	ids := make([]entity.DeploymentPresetID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = presetID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeDeploymentRevisionPreset200JSONResponse(payload(res)), nil
}

func presetID(id openapi_types.UUID) entity.DeploymentPresetID {
	return entity.NewID[entity.DeploymentPresetKind](id)
}

func createInput(b gen.CreateDeploymentRevisionPresetInput) (deploymentrevisionpreset.CreateInput, error) {
	in := deploymentrevisionpreset.CreateInput{
		RuntimeVariantID: entity.NewID[entity.RuntimeVariantKind](b.RuntimeVariantId), Name: b.Name, Description: b.Description,
		ImageID: entity.NewID[entity.ImageKind](b.ImageId), StartupCommand: b.StartupCommand, BootstrapScript: b.BootstrapScript,
	}
	if b.ClusterMode != nil {
		m := clusterMode(*b.ClusterMode)
		in.ClusterMode = &m
	}
	if b.ClusterSize != nil {
		n := int32(*b.ClusterSize)
		in.ClusterSize = &n
	}
	var err error
	if in.ResourceOpts, err = raw(b.ResourceOpts); err != nil {
		return in, err
	}
	if in.Environ, err = raw(b.Environ); err != nil {
		return in, err
	}
	if in.ModelDefinition, err = raw(b.ModelDefinition); err != nil {
		return in, err
	}
	if b.ResourceSlots != nil {
		in.Slots = slots(*b.ResourceSlots)
	}
	if b.PresetValues != nil {
		in.Values = values(*b.PresetValues)
	}
	if d := b.DeploymentDefaults; d != nil {
		if d.IngressFrontends != nil {
			in.Defaults.IngressFrontends = frontends(*d.IngressFrontends)
		}
		in.Defaults.ReplicaCount = int32Ptr(d.ReplicaCount)
		in.Defaults.RevisionHistoryLimit = int32Ptr(d.RevisionHistoryLimit)
		in.Defaults.Strategy = d.Strategy
		if in.Defaults.StrategySettings, err = raw(d.StrategySettings); err != nil {
			return in, err
		}
	}
	return in, nil
}

func updateInput(b gen.UpdateDeploymentRevisionPresetInput) (deploymentrevisionpreset.UpdateInput, error) {
	in := deploymentrevisionpreset.UpdateInput{
		Name: b.Name, Rank: int32Ptr(b.Rank), Description: b.Description, StartupCommand: b.StartupCommand,
		BootstrapScript: b.BootstrapScript, ClusterSize: int32Ptr(b.ClusterSize),
	}
	if b.ImageId != nil {
		id := entity.NewID[entity.ImageKind](*b.ImageId)
		in.ImageID = &id
	}
	if b.ClusterMode != nil {
		m := clusterMode(*b.ClusterMode)
		in.ClusterMode = &m
	}
	var err error
	if in.ResourceOpts, err = raw(b.ResourceOpts); err != nil {
		return in, err
	}
	if in.Environ, err = raw(b.Environ); err != nil {
		return in, err
	}
	if b.ModelDefinition.IsNull() {
		in.ModelDefinition = patch.Null[json.RawMessage]()
	} else if m, ok := b.ModelDefinition.Get(); ok {
		encoded, err := json.Marshal(m)
		if err != nil {
			return in, deploymentrevisionpresetapi.InvalidFilter("model_definition is not JSON")
		}
		in.ModelDefinition = patch.Set(json.RawMessage(encoded))
	}
	if b.ResourceSlots != nil {
		in.Slots = slots(*b.ResourceSlots)
	}
	if b.PresetValues != nil {
		in.Values = values(*b.PresetValues)
	}
	if d := b.DeploymentDefaults; d != nil {
		if list, ok := d.IngressFrontends.Get(); ok {
			in.Defaults.IngressFrontends = patch.Set(frontends(list))
		} else if d.IngressFrontends.IsNull() {
			in.Defaults.IngressFrontends = patch.Null[[]deploymentrevisionpreset.IngressFrontend]()
		}
		in.Defaults.ReplicaCount = int32Ptr(d.ReplicaCount)
		in.Defaults.RevisionHistoryLimit = narrow(d.RevisionHistoryLimit)
		in.Defaults.Strategy = d.Strategy
		if in.Defaults.StrategySettings, err = raw(d.StrategySettings); err != nil {
			return in, err
		}
	}
	return in, nil
}

// frontends converts the list of a preset input; the result is not nil.
func frontends(in []gen.PresetIngressFrontendInput) []deploymentrevisionpreset.IngressFrontend {
	out := make([]deploymentrevisionpreset.IngressFrontend, len(in))
	for i, f := range in {
		out[i] = deploymentrevisionpreset.IngressFrontend{
			TargetPort: int32Ptr(f.TargetPort), GroupID: entity.NewID[ingressgatewaygroupentity.Kind](f.IngressGatewayGroupId),
		}
	}
	return out
}

func narrow(v patch.Value[int]) patch.Value[int32] {
	if n, ok := v.Get(); ok {
		return patch.Set(int32(n))
	}
	if v.IsNull() {
		return patch.Null[int32]()
	}
	return patch.Value[int32]{}
}

func int32Ptr(n *int) *int32 {
	if n == nil {
		return nil
	}
	v := int32(*n)
	return &v
}

// raw encodes a JSON value of the body, nil for a value that is not sent.
func raw(v *gen.JSON) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(*v)
	if err != nil {
		return nil, deploymentrevisionpresetapi.InvalidFilter("the value is not JSON")
	}
	return b, nil
}

func slots(in []gen.ResourceSlotQuantityInput) []deploymentrevisionpreset.Slot {
	out := make([]deploymentrevisionpreset.Slot, len(in))
	for i, s := range in {
		out[i] = deploymentrevisionpreset.Slot{Name: s.SlotName, Quantity: s.Quantity}
	}
	return out
}

func values(in []gen.RuntimeVariantPresetValueInput) []deploymentrevisionpreset.Value {
	out := make([]deploymentrevisionpreset.Value, len(in))
	for i, v := range in {
		out[i] = deploymentrevisionpreset.Value{RuntimeVariantPresetID: entity.NewID[entity.RuntimeVariantPresetKind](v.RuntimeVariantPresetId), Value: v.Value}
	}
	return out
}

func clusterMode(m gen.ClusterMode) deploymentrevisionpreset.ClusterMode {
	if m == gen.MultiNode {
		return deploymentrevisionpreset.ClusterMultiNode
	}
	return deploymentrevisionpreset.ClusterSingleNode
}

func restClusterMode(m deploymentrevisionpreset.ClusterMode) gen.ClusterMode {
	if m == deploymentrevisionpreset.ClusterMultiNode {
		return gen.MultiNode
	}
	return gen.SingleNode
}

// jsonOf returns a stored JSON value as the generated JSON type; an empty value is an empty object.
func jsonOf(b json.RawMessage) gen.JSON {
	if len(b) == 0 {
		return json.RawMessage(`{}`)
	}
	return b
}

func response(v deploymentrevisionpreset.Preset) gen.DeploymentRevisionPreset {
	out := gen.DeploymentRevisionPreset{
		Id: v.ID.UUID(), RuntimeVariantId: v.RuntimeVariantID.UUID(), Name: v.Name, Description: v.Description, Rank: int(v.Rank),
		ImageId: v.ImageID.UUID(), ClusterMode: restClusterMode(v.ClusterMode), ClusterSize: int(v.ClusterSize),
		ResourceOpts: jsonOf(v.ResourceOpts), ResourceSlots: make([]gen.ResourceSlotQuantity, len(v.Slots)),
		StartupCommand: v.StartupCommand, BootstrapScript: v.BootstrapScript, Environ: jsonOf(v.Environ),
		PresetValues: make([]gen.RuntimeVariantPresetValue, len(v.Values)), CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		DeploymentDefaults: gen.PresetDeploymentDefaults{
			IngressFrontends: frontendResponses(v.Defaults.IngressFrontends), ReplicaCount: int(v.Defaults.ReplicaCount), Strategy: v.Defaults.Strategy,
			StrategySettings: jsonOf(v.Defaults.StrategySettings),
		},
	}
	if v.Defaults.RevisionHistoryLimit != nil {
		n := int(*v.Defaults.RevisionHistoryLimit)
		out.DeploymentDefaults.RevisionHistoryLimit = &n
	}
	if len(v.ModelDefinition) > 0 {
		md := gen.JSON(v.ModelDefinition)
		out.ModelDefinition = &md
	}
	for i, s := range v.Slots {
		out.ResourceSlots[i] = gen.ResourceSlotQuantity{SlotName: s.Name, Quantity: s.Quantity}
	}
	for i, p := range v.Values {
		out.PresetValues[i] = gen.RuntimeVariantPresetValue{RuntimeVariantPresetId: p.RuntimeVariantPresetID.UUID(), Value: p.Value}
	}
	return out
}

func pageOf(res query.Result[deploymentrevisionpreset.Preset]) gen.DeploymentRevisionPresetPage {
	out := gen.DeploymentRevisionPresetPage{Items: make([]gen.DeploymentRevisionPreset, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func payload(res query.Partial[entity.DeploymentPresetID, deploymentrevisionpreset.Preset]) gen.PartialBulkDeploymentRevisionPresetPayload {
	out := gen.PartialBulkDeploymentRevisionPresetPayload{
		Successes: make([]gen.DeploymentRevisionPreset, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: deploymentrevisionpresetapi.FailureMessage(f.Err)})
	}
	return out
}

func orders(keys []gen.DeploymentRevisionPresetOrderBy) ([]query.Order[deploymentrevisionpreset.OrderField], error) {
	out := make([]query.Order[deploymentrevisionpreset.OrderField], 0, len(keys))
	for _, k := range keys {
		var field deploymentrevisionpreset.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = deploymentrevisionpreset.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = deploymentrevisionpreset.OrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = deploymentrevisionpreset.OrderName, *k.Name
		case k.Rank != nil:
			field, dir = deploymentrevisionpreset.OrderRank, *k.Rank
		default:
			continue
		}
		d, err := restfilter.Direction(deploymentrevisionpresetapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[deploymentrevisionpreset.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

// frontendResponses keeps nil, not specified, and empty, none, apart.
func frontendResponses(in []deploymentrevisionpreset.IngressFrontend) *[]gen.PresetIngressFrontend {
	if in == nil {
		return nil
	}
	out := make([]gen.PresetIngressFrontend, len(in))
	for i, f := range in {
		out[i] = gen.PresetIngressFrontend{IngressGatewayGroupId: f.GroupID.UUID()}
		if f.TargetPort != nil {
			port := int(*f.TargetPort)
			out[i].TargetPort = &port
		}
	}
	return &out
}
