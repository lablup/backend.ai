package modelcardsrest

import (
	"context"
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/modelcardapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/modelcards/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/modelcard"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops modelcardapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops modelcardapi.Ops, v *validate.Validator) {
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

// CreateModelCard creates a model card in a model-store project.
func (h *Handler) CreateModelCard(ctx context.Context, req gen.CreateModelCardRequestObject) (gen.CreateModelCardResponseObject, error) {
	v, err := h.ops.Create(ctx, createInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.CreateModelCard201JSONResponse(response(v)), nil
}

// GetModelCard reads one model card.
func (h *Handler) GetModelCard(ctx context.Context, req gen.GetModelCardRequestObject) (gen.GetModelCardResponseObject, error) {
	v, err := h.ops.Get(ctx, cardID(req.ModelCardId))
	if err != nil {
		return nil, err
	}
	return gen.GetModelCard200JSONResponse(response(v)), nil
}

// AdminSearchModelCards reads one page of model cards.
func (h *Handler) AdminSearchModelCards(ctx context.Context, req gen.AdminSearchModelCardsRequestObject) (gen.AdminSearchModelCardsResponseObject, error) {
	var in modelcard.SearchInput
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
	return gen.AdminSearchModelCards200JSONResponse(pageOf(res)), nil
}

// ScopedSearchModelCards reads one page of the model cards of domains, projects and users.
func (h *Handler) ScopedSearchModelCards(ctx context.Context, req gen.ScopedSearchModelCardsRequestObject) (gen.ScopedSearchModelCardsResponseObject, error) {
	b := req.Body
	var in modelcard.SearchInput
	var err error
	if in.Page, err = (pageinput.Args{Limit: b.Limit, Offset: b.Offset}).Page(); err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	if b.OrderBy != nil {
		if in.Order, err = orders(*b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedSearch(ctx, scopes(*b.Scope), in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchModelCards200JSONResponse(pageOf(res)), nil
}

// SearchModelCardAvailablePresets reads one page of the presets the model card fits.
func (h *Handler) SearchModelCardAvailablePresets(ctx context.Context, req gen.SearchModelCardAvailablePresetsRequestObject) (gen.SearchModelCardAvailablePresetsResponseObject, error) {
	var in deploymentrevisionpreset.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in.Page, err = (pageinput.Args{Limit: b.Limit, Offset: b.Offset}).Page(); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			in.Filter = presetFilter(*b.Filter)
		}
		if b.OrderBy != nil {
			if in.Order, err = presetOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.AvailablePresets(ctx, cardID(req.ModelCardId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchModelCardAvailablePresets200JSONResponse(presetPage(res)), nil
}

// UpdateModelCard changes the fields sent.
func (h *Handler) UpdateModelCard(ctx context.Context, req gen.UpdateModelCardRequestObject) (gen.UpdateModelCardResponseObject, error) {
	v, err := h.ops.Update(ctx, cardID(req.ModelCardId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateModelCard200JSONResponse(response(v)), nil
}

// PurgeModelCard deletes a model card.
func (h *Handler) PurgeModelCard(ctx context.Context, req gen.PurgeModelCardRequestObject) (gen.PurgeModelCardResponseObject, error) {
	v, err := h.ops.Purge(ctx, cardID(req.ModelCardId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeModelCard200JSONResponse(response(v)), nil
}

// PartialBulkUpdateModelCard updates each model card of the items.
func (h *Handler) PartialBulkUpdateModelCard(ctx context.Context, req gen.PartialBulkUpdateModelCardRequestObject) (gen.PartialBulkUpdateModelCardResponseObject, error) {
	items := make([]modelcard.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = modelcard.UpdateItem{ID: cardID(it.Id), Input: updateInput(*it.Input)}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateModelCard200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeModelCard deletes each model card of the ids.
func (h *Handler) PartialBulkPurgeModelCard(ctx context.Context, req gen.PartialBulkPurgeModelCardRequestObject) (gen.PartialBulkPurgeModelCardResponseObject, error) {
	ids := make([]entity.ModelCardID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = cardID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeModelCard200JSONResponse(payload(res)), nil
}

func cardID(id openapi_types.UUID) entity.ModelCardID { return entity.NewID[entity.ModelCardKind](id) }

func scopes(s gen.ModelCardScope) []modelcard.Scope {
	var out []modelcard.Scope
	if s.DomainIds != nil {
		for _, id := range *s.DomainIds {
			out = append(out, modelcard.DomainScope(entity.NewID[entity.DomainKind](id)))
		}
	}
	if s.ProjectIds != nil {
		for _, id := range *s.ProjectIds {
			out = append(out, modelcard.ProjectScope(entity.NewID[entity.ProjectKind](id)))
		}
	}
	if s.UserIds != nil {
		for _, id := range *s.UserIds {
			out = append(out, modelcard.UserScope(entity.NewID[entity.UserKind](id)))
		}
	}
	return out
}

func accessLevel(l *gen.ModelCardAccessLevel) *modelcard.AccessLevel {
	if l == nil {
		return nil
	}
	v := modelcard.AccessLevel(*l)
	return &v
}

func requirements(in *[]gen.ModelCardResourceRequirementInput) []modelcard.Requirement {
	if in == nil {
		return nil
	}
	out := make([]modelcard.Requirement, len(*in))
	for i, r := range *in {
		out[i] = modelcard.Requirement{SlotName: r.SlotName, MinQuantity: *r.MinQuantity}
	}
	return out
}

func createInput(b gen.CreateModelCardInput) modelcard.CreateInput {
	in := modelcard.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](b.ProjectId), Name: b.Name, VFolderID: entity.NewID[entity.VFolderKind](b.VfolderId),
		Author: b.Author, Title: b.Title, ModelVersion: b.ModelVersion, Description: b.Description, Task: b.Task, Category: b.Category,
		Architecture: b.Architecture, License: b.License, Readme: b.Readme, AccessLevel: accessLevel(b.AccessLevel),
		Requirements: requirements(b.ResourceRequirements),
	}
	if b.Framework != nil {
		in.Framework = *b.Framework
	}
	if b.Label != nil {
		in.Label = *b.Label
	}
	return in
}

func updateInput(b gen.UpdateModelCardInput) modelcard.UpdateInput {
	in := modelcard.UpdateInput{
		Name: b.Name, Author: b.Author, Title: b.Title, ModelVersion: b.ModelVersion, Description: b.Description, Task: b.Task,
		Category: b.Category, Architecture: b.Architecture, License: b.License, Readme: b.Readme, AccessLevel: accessLevel(b.AccessLevel),
		Requirements: requirements(b.ResourceRequirements),
	}
	if b.VfolderId != nil {
		id := entity.NewID[entity.VFolderKind](*b.VfolderId)
		in.VFolderID = &id
	}
	if b.Framework != nil {
		in.Framework = *b.Framework
	}
	if b.Label != nil {
		in.Label = *b.Label
	}
	return in
}

func response(v modelcard.ModelCard) gen.ModelCard {
	out := gen.ModelCard{
		Id: v.ID.UUID(), Name: v.Name, ProjectId: v.ProjectID.UUID(), VfolderId: v.VFolderID.UUID(),
		Author: v.Author, Title: v.Title, ModelVersion: v.ModelVersion, Description: v.Description, Task: v.Task,
		Category: v.Category, Architecture: v.Architecture, License: v.License, Readme: v.Readme,
		Framework: nonNil(v.Framework), Label: nonNil(v.Label), AccessLevel: gen.ModelCardAccessLevel(v.AccessLevel),
		ResourceRequirements: make([]gen.ModelCardResourceRequirement, len(v.Requirements)), CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.CreatorID != nil {
		id := v.CreatorID.UUID()
		out.CreatorId = &id
	}
	for i, r := range v.Requirements {
		out.ResourceRequirements[i] = gen.ModelCardResourceRequirement{SlotName: r.SlotName, MinQuantity: r.MinQuantity}
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func pageOf(res query.Result[modelcard.ModelCard]) gen.ModelCardPage {
	out := gen.ModelCardPage{Items: make([]gen.ModelCard, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func payload(res query.Partial[entity.ModelCardID, modelcard.ModelCard]) gen.PartialBulkModelCardPayload {
	out := gen.PartialBulkModelCardPayload{
		Successes: make([]gen.ModelCard, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: modelcardapi.FailureMessage(f.Err)})
	}
	return out
}

func orders(keys []gen.ModelCardOrderBy) ([]query.Order[modelcard.OrderField], error) {
	out := make([]query.Order[modelcard.OrderField], 0, len(keys))
	for _, k := range keys {
		var field modelcard.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = modelcard.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = modelcard.OrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = modelcard.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(modelcardapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[modelcard.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func presetOrders(keys []gen.DeploymentRevisionPresetOrderBy) ([]query.Order[deploymentrevisionpreset.OrderField], error) {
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
		d, err := restfilter.Direction(modelcardapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[deploymentrevisionpreset.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func presetPage(res query.Result[deploymentrevisionpreset.Preset]) gen.DeploymentRevisionPresetPage {
	out := gen.DeploymentRevisionPresetPage{Items: make([]gen.DeploymentRevisionPreset, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, presetResponse(v))
	}
	return out
}

func jsonOf(b json.RawMessage) gen.JSON {
	if len(b) == 0 {
		return json.RawMessage(`{}`)
	}
	return b
}

func presetResponse(v deploymentrevisionpreset.Preset) gen.DeploymentRevisionPreset {
	mode := gen.SingleNode
	if v.ClusterMode == deploymentrevisionpreset.ClusterMultiNode {
		mode = gen.MultiNode
	}
	out := gen.DeploymentRevisionPreset{
		Id: v.ID.UUID(), RuntimeVariantId: v.RuntimeVariantID.UUID(), Name: v.Name, Description: v.Description, Rank: int(v.Rank),
		ImageId: v.ImageID.UUID(), ClusterMode: mode, ClusterSize: int(v.ClusterSize),
		ResourceOpts: jsonOf(v.ResourceOpts), ResourceSlots: make([]gen.ResourceSlotQuantity, len(v.Slots)),
		StartupCommand: v.StartupCommand, BootstrapScript: v.BootstrapScript, Environ: jsonOf(v.Environ),
		PresetValues: make([]gen.RuntimeVariantPresetValue, len(v.Values)), CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		DeploymentDefaults: gen.PresetDeploymentDefaults{
			IngressFrontends: presetFrontends(v.Defaults.IngressFrontends), ReplicaCount: int(v.Defaults.ReplicaCount), Strategy: v.Defaults.Strategy,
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

// presetFrontends keeps nil, not specified, and empty, none, apart.
func presetFrontends(in []deploymentrevisionpreset.IngressFrontend) *[]gen.PresetIngressFrontend {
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
