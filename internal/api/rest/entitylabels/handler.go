package entitylabelsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/entitylabelapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/entitylabels/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entitylabel"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops entitylabelapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops entitylabelapi.Ops, v *validate.Validator) {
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

// SetEntityLabel gives the label of a target with a key the value.
func (h *Handler) SetEntityLabel(ctx context.Context, req gen.SetEntityLabelRequestObject) (gen.SetEntityLabelResponseObject, error) {
	v, err := h.ops.Set(ctx, setInput(req.Body.Target, req.Body.Key, req.Body.Value))
	if err != nil {
		return nil, err
	}
	return gen.SetEntityLabel200JSONResponse(response(v)), nil
}

// PartialBulkSetEntityLabel sets each label of the items.
func (h *Handler) PartialBulkSetEntityLabel(ctx context.Context, req gen.PartialBulkSetEntityLabelRequestObject) (gen.PartialBulkSetEntityLabelResponseObject, error) {
	items := make([]entitylabel.SetInput, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = setInput(it.Target, it.Key, it.Value)
	}
	res, err := h.ops.PartialBulkSet(ctx, items)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkSetEntityLabelPayload{
		Successes: make([]gen.EntityLabel, 0, len(res.Labels)),
		Failed:    []gen.PartialBulkSetEntityLabelFailure{},
	}
	for _, l := range res.Labels {
		out.Successes = append(out.Successes, response(l))
	}
	for _, f := range res.Failed {
		for _, it := range items {
			if it.Target == f.Target {
				out.Failed = append(out.Failed, gen.PartialBulkSetEntityLabelFailure{
					EntityType: string(f.Target.Type), EntityId: f.Target.UUID, Key: it.Key, Message: entitylabelapi.FailureMessage(f.Err),
				})
			}
		}
	}
	return gen.PartialBulkSetEntityLabel200JSONResponse(out), nil
}

// ScopedSearchEntityLabels reads one page of the labels of the targets.
func (h *Handler) ScopedSearchEntityLabels(ctx context.Context, req gen.ScopedSearchEntityLabelsRequestObject) (gen.ScopedSearchEntityLabelsResponseObject, error) {
	b := req.Body
	page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	in := entitylabel.ScopedSearchInput{Page: page}
	for _, t := range b.Scope.Targets {
		in.Targets = append(in.Targets, entity.RuntimeID{Type: entity.Type(t.Type), UUID: t.Id})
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
	res, err := h.ops.ScopedSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.EntityLabelPage{Items: make([]gen.EntityLabel, 0, len(res.Items)), TotalCount: res.Total}
	for _, l := range res.Items {
		out.Items = append(out.Items, response(l))
	}
	return gen.ScopedSearchEntityLabels200JSONResponse(out), nil
}

// GetEntityLabel reads one label.
func (h *Handler) GetEntityLabel(ctx context.Context, req gen.GetEntityLabelRequestObject) (gen.GetEntityLabelResponseObject, error) {
	v, err := h.ops.Get(ctx, labelID(req.EntityLabelId))
	if err != nil {
		return nil, err
	}
	return gen.GetEntityLabel200JSONResponse(response(v)), nil
}

// PurgeEntityLabel deletes a label.
func (h *Handler) PurgeEntityLabel(ctx context.Context, req gen.PurgeEntityLabelRequestObject) (gen.PurgeEntityLabelResponseObject, error) {
	v, err := h.ops.Purge(ctx, labelID(req.EntityLabelId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeEntityLabel200JSONResponse(response(v)), nil
}

// PartialBulkPurgeEntityLabel deletes each label of the ids.
func (h *Handler) PartialBulkPurgeEntityLabel(ctx context.Context, req gen.PartialBulkPurgeEntityLabelRequestObject) (gen.PartialBulkPurgeEntityLabelResponseObject, error) {
	ids := make([]entity.EntityLabelID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = labelID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkEntityLabelPayload{
		Successes: make([]gen.EntityLabel, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, l := range res.Successes {
		out.Successes = append(out.Successes, response(l))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: entitylabelapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkPurgeEntityLabel200JSONResponse(out), nil
}

func labelID(id openapi_types.UUID) entity.EntityLabelID {
	return entity.NewFieldID[entity.EntityLabelKind](id)
}

func setInput(t gen.EntityLabelTargetInput, key, value string) entitylabel.SetInput {
	return entitylabel.SetInput{Target: entity.RuntimeID{Type: entity.Type(t.Type), UUID: t.Id}, Key: key, Value: value}
}

func response(l entitylabel.Label) gen.EntityLabel {
	return gen.EntityLabel{
		Id: l.ID.UUID(), EntityType: string(l.Owner.Type), EntityId: l.Owner.UUID,
		Key: l.Key, Value: l.Value, CreatedAt: l.CreatedAt, UpdatedAt: l.UpdatedAt,
	}
}

func orders(keys []gen.EntityLabelOrderBy) ([]query.Order[entitylabel.OrderField], error) {
	out := make([]query.Order[entitylabel.OrderField], 0, len(keys))
	for _, k := range keys {
		var field entitylabel.OrderField
		var dir gen.OrderDirection
		switch {
		case k.Key != nil:
			field, dir = entitylabel.OrderKey, *k.Key
		case k.Value != nil:
			field, dir = entitylabel.OrderValue, *k.Value
		case k.CreatedAt != nil:
			field, dir = entitylabel.OrderCreatedAt, *k.CreatedAt
		default:
			continue
		}
		d, err := restfilter.Direction(entitylabelapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[entitylabel.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}
