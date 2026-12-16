package idlecheckersrest

import (
	"context"
	"encoding/json"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/idlecheckerapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/idlecheckers/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminCreateIdleChecker creates an idle checker.
func (h *Handler) AdminCreateIdleChecker(ctx context.Context, req gen.AdminCreateIdleCheckerRequestObject) (gen.AdminCreateIdleCheckerResponseObject, error) {
	b := req.Body
	settings, err := json.Marshal(b.Settings)
	if err != nil {
		return nil, idlecheckerapi.InvalidInput(errcode.Create, "settings is not JSON")
	}
	in := idlechecker.CreateInput{
		Name: b.Name, Description: b.Description, Type: b.Type, Settings: settings,
		TargetSessionTypes: sessionTypes(b.TargetSessionTypes), InitialGracePeriodSeconds: b.InitialGracePeriodSeconds,
	}
	if b.MetricPresetId != nil {
		id := entity.NewID[entity.MetricPresetKind](*b.MetricPresetId)
		in.MetricPresetID = &id
	}
	v, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateIdleChecker201JSONResponse(checkerResponse(v)), nil
}

// GetIdleChecker reads one idle checker.
func (h *Handler) GetIdleChecker(ctx context.Context, req gen.GetIdleCheckerRequestObject) (gen.GetIdleCheckerResponseObject, error) {
	v, err := h.ops.Get(ctx, checkerID(req.IdleCheckerId))
	if err != nil {
		return nil, err
	}
	return gen.GetIdleChecker200JSONResponse(checkerResponse(v)), nil
}

// AdminSearchIdleCheckers reads one page of idle checkers.
func (h *Handler) AdminSearchIdleCheckers(ctx context.Context, req gen.AdminSearchIdleCheckersRequestObject) (gen.AdminSearchIdleCheckersResponseObject, error) {
	var in idlechecker.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = checkerFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = checkerOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchIdleCheckers200JSONResponse(checkerPage(res)), nil
}

// ListIdleCheckerTypes lists the checker types with the JSON schema of their settings.
func (h *Handler) ListIdleCheckerTypes(ctx context.Context, _ gen.ListIdleCheckerTypesRequestObject) (gen.ListIdleCheckerTypesResponseObject, error) {
	kinds, err := h.ops.Types(ctx)
	if err != nil {
		return nil, err
	}
	out := make(gen.ListIdleCheckerTypes200JSONResponse, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, gen.IdleCheckerKind{Name: string(k.Name), SettingsSchema: k.SettingsSchema})
	}
	return out, nil
}

// UpdateIdleChecker changes the fields sent.
func (h *Handler) UpdateIdleChecker(ctx context.Context, req gen.UpdateIdleCheckerRequestObject) (gen.UpdateIdleCheckerResponseObject, error) {
	in, err := checkerUpdateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, checkerID(req.IdleCheckerId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateIdleChecker200JSONResponse(checkerResponse(v)), nil
}

// PurgeIdleChecker deletes an idle checker with its bindings and its session checks.
func (h *Handler) PurgeIdleChecker(ctx context.Context, req gen.PurgeIdleCheckerRequestObject) (gen.PurgeIdleCheckerResponseObject, error) {
	v, err := h.ops.Purge(ctx, checkerID(req.IdleCheckerId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeIdleChecker200JSONResponse(checkerResponse(v)), nil
}

// PartialBulkPurgeIdleChecker deletes each idle checker of the ids.
func (h *Handler) PartialBulkPurgeIdleChecker(ctx context.Context, req gen.PartialBulkPurgeIdleCheckerRequestObject) (gen.PartialBulkPurgeIdleCheckerResponseObject, error) {
	ids := make([]entity.IdleCheckerID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = checkerID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeIdleChecker200JSONResponse(checkerPayload(res)), nil
}

func checkerID(id openapi_types.UUID) entity.IdleCheckerID {
	return entity.NewID[entity.IdleCheckerKind](id)
}

func sessionTypes(in []gen.SessionType) []string {
	out := make([]string, len(in))
	for i, t := range in {
		out[i] = string(t)
	}
	return out
}

// checkerUpdateInput converts an update body: a field left out stays, and a description and a
// metric preset sent as null are cleared.
func checkerUpdateInput(b gen.UpdateIdleCheckerInput) (idlechecker.UpdateInput, error) {
	var in idlechecker.UpdateInput
	if b.Name != nil {
		in.Name = patch.Set(*b.Name)
	}
	if b.Type != nil {
		in.Type = patch.Set(*b.Type)
	}
	if b.Settings != nil {
		raw, err := json.Marshal(*b.Settings)
		if err != nil {
			return in, idlecheckerapi.InvalidInput(errcode.Update, "settings is not JSON")
		}
		in.Settings = patch.Set(raw)
	}
	if b.TargetSessionTypes != nil {
		in.TargetSessionTypes = patch.Set(sessionTypes(*b.TargetSessionTypes))
	}
	if b.InitialGracePeriodSeconds != nil {
		in.InitialGracePeriodSeconds = patch.Set(*b.InitialGracePeriodSeconds)
	}
	in.Description = b.Description
	switch {
	case b.MetricPresetId.IsNull():
		in.MetricPresetID = patch.Null[entity.MetricPresetID]()
	case b.MetricPresetId.IsSet():
		raw, _ := b.MetricPresetId.Get()
		id, err := entity.ParseID[entity.MetricPresetKind](raw)
		if err != nil {
			return in, idlecheckerapi.InvalidInput(errcode.Update, "metric_preset_id is not a UUID")
		}
		in.MetricPresetID = patch.Set(id)
	}
	return in, nil
}

func checkerResponse(v idlechecker.IdleChecker) gen.IdleChecker {
	out := gen.IdleChecker{
		Id: v.ID.UUID(), Name: v.Name, Description: v.Description, Type: v.Type,
		Settings: json.RawMessage(v.Settings.JSON()), InitialGracePeriodSeconds: int(v.InitialGracePeriodSeconds),
		TargetSessionTypes: make([]gen.SessionType, len(v.TargetSessionTypes)),
		CreatedAt:          v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	for i, t := range v.TargetSessionTypes {
		out.TargetSessionTypes[i] = gen.SessionType(t)
	}
	if v.MetricPresetID != nil {
		id := v.MetricPresetID.UUID()
		out.MetricPresetId = &id
	}
	return out
}

func checkerPage(res query.Result[idlechecker.IdleChecker]) gen.IdleCheckerPage {
	out := gen.IdleCheckerPage{Items: make([]gen.IdleChecker, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, checkerResponse(v))
	}
	return out
}

func checkerPayload(res query.Partial[entity.IdleCheckerID, idlechecker.IdleChecker]) gen.PartialBulkIdleCheckerPayload {
	out := gen.PartialBulkIdleCheckerPayload{
		Successes: make([]gen.IdleChecker, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, checkerResponse(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: idlecheckerapi.FailureMessage(f.Err)})
	}
	return out
}

func checkerOrders(keys []gen.IdleCheckerOrderBy) ([]query.Order[idlechecker.OrderField], error) {
	out := make([]query.Order[idlechecker.OrderField], 0, len(keys))
	for _, k := range keys {
		var field idlechecker.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = idlechecker.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = idlechecker.OrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = idlechecker.OrderName, *k.Name
		case k.Type != nil:
			field, dir = idlechecker.OrderType, *k.Type
		default:
			continue
		}
		d, err := restfilter.Direction(idlecheckerapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[idlechecker.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func checkerFilter(f gen.AdminIdleCheckerFilter) (idlechecker.Filter, error) {
	out := idlechecker.Filter{
		EntityID:  restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:      restfilter.String((*restfilter.StringInput)(f.Name)),
		Type:      restfilter.String((*restfilter.StringInput)(f.Type)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	var err error
	if out.And, err = checkerNested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = checkerNested(f.OR); err != nil {
		return out, err
	}
	out.Not, err = checkerNested(f.NOT)
	return out, err
}

func checkerNested(list *[]gen.AdminIdleCheckerFilter) ([]idlechecker.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]idlechecker.Filter, len(*list))
	for i, f := range *list {
		c, err := checkerFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
