package notificationrulesrest

import (
	"context"
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/notificationruleapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/notificationrules/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops    notificationruleapi.Ops
	tester notificationruleapi.Tester
}

// Deps are the operations the tag calls.
type Deps struct {
	Ops    notificationruleapi.Ops
	Tester notificationruleapi.Tester
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, d Deps, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: d.Ops, tester: d.Tester}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminCreateNotificationRule creates a notification rule.
func (h *Handler) AdminCreateNotificationRule(ctx context.Context, req gen.AdminCreateNotificationRuleRequestObject) (gen.AdminCreateNotificationRuleResponseObject, error) {
	b := req.Body
	v, err := h.ops.Create(ctx, notificationrule.CreateInput{
		Name: b.Name, Description: b.Description, RuleType: b.RuleType, ChannelID: channelID(b.ChannelId),
		MessageTemplate: b.MessageTemplate, Enabled: b.Enabled,
	})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateNotificationRule201JSONResponse(response(v)), nil
}

// GetNotificationRule reads one notification rule.
func (h *Handler) GetNotificationRule(ctx context.Context, req gen.GetNotificationRuleRequestObject) (gen.GetNotificationRuleResponseObject, error) {
	v, err := h.ops.Get(ctx, ruleID(req.NotificationRuleId))
	if err != nil {
		return nil, err
	}
	return gen.GetNotificationRule200JSONResponse(response(v)), nil
}

// UpdateNotificationRule changes the fields sent.
func (h *Handler) UpdateNotificationRule(ctx context.Context, req gen.UpdateNotificationRuleRequestObject) (gen.UpdateNotificationRuleResponseObject, error) {
	v, err := h.ops.Update(ctx, ruleID(req.NotificationRuleId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateNotificationRule200JSONResponse(response(v)), nil
}

// PartialBulkUpdateNotificationRule updates each rule of the items.
func (h *Handler) PartialBulkUpdateNotificationRule(ctx context.Context, req gen.PartialBulkUpdateNotificationRuleRequestObject) (gen.PartialBulkUpdateNotificationRuleResponseObject, error) {
	items := make([]notificationrule.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = notificationrule.UpdateItem{ID: ruleID(it.Id), Input: updateInput(*it.Input)}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateNotificationRule200JSONResponse(payload(res)), nil
}

// PurgeNotificationRule deletes a rule and its deliveries in the request.
func (h *Handler) PurgeNotificationRule(ctx context.Context, req gen.PurgeNotificationRuleRequestObject) (gen.PurgeNotificationRuleResponseObject, error) {
	v, err := h.ops.Purge(ctx, ruleID(req.NotificationRuleId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeNotificationRule200JSONResponse(response(v)), nil
}

// PartialBulkPurgeNotificationRule purges each rule of the ids.
func (h *Handler) PartialBulkPurgeNotificationRule(ctx context.Context, req gen.PartialBulkPurgeNotificationRuleRequestObject) (gen.PartialBulkPurgeNotificationRuleResponseObject, error) {
	ids := make([]entity.NotificationRuleID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = ruleID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeNotificationRule200JSONResponse(payload(res)), nil
}

// AdminSearchNotificationRules reads one page of notification rules.
func (h *Handler) AdminSearchNotificationRules(ctx context.Context, req gen.AdminSearchNotificationRulesRequestObject) (gen.AdminSearchNotificationRulesResponseObject, error) {
	var in notificationrule.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = globalFilter(*b.Filter); err != nil {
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
	out := gen.NotificationRulePage{Items: make([]gen.NotificationRule, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.AdminSearchNotificationRules200JSONResponse(out), nil
}

// SearchNotificationRuleDeliveries reads one page of the deliveries of a rule, the newest first.
func (h *Handler) SearchNotificationRuleDeliveries(ctx context.Context, req gen.SearchNotificationRuleDeliveriesRequestObject) (gen.SearchNotificationRuleDeliveriesResponseObject, error) {
	var in notificationrule.DeliveryInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
	}
	res, err := h.ops.Deliveries(ctx, ruleID(req.NotificationRuleId), in)
	if err != nil {
		return nil, err
	}
	out := gen.NotificationDeliveryPage{Items: make([]gen.NotificationDelivery, 0, len(res.Items)), TotalCount: res.Total}
	for _, d := range res.Items {
		out.Items = append(out.Items, gen.NotificationDelivery{
			RuleId:       d.RuleID.UUID(),
			HistoryId:    d.HistoryID,
			TargetType:   d.TargetType,
			TargetId:     d.TargetID,
			Status:       gen.NotificationDeliveryStatus(d.Status),
			Attempts:     d.Attempts,
			ErrorMessage: d.ErrorMessage,
			CreatedAt:    d.CreatedAt,
			UpdatedAt:    d.UpdatedAt,
		})
	}
	return gen.SearchNotificationRuleDeliveries200JSONResponse(out), nil
}

// GetNotificationRuleTypes lists the rule types.
func (h *Handler) GetNotificationRuleTypes(ctx context.Context, _ gen.GetNotificationRuleTypesRequestObject) (gen.GetNotificationRuleTypesResponseObject, error) {
	types, err := h.ops.Types(ctx)
	if err != nil {
		return nil, err
	}
	out := gen.NotificationRuleTypes{Items: make([]gen.NotificationRuleType, 0, len(types))}
	for _, t := range types {
		desc := t.Description
		out.Items = append(out.Items, gen.NotificationRuleType{Name: t.Name, Description: &desc, DataSchema: json.RawMessage(t.DataSchema)})
	}
	return gen.GetNotificationRuleTypes200JSONResponse(out), nil
}

// TestNotificationRule sends a test message of the rule.
func (h *Handler) TestNotificationRule(ctx context.Context, req gen.TestNotificationRuleRequestObject) (gen.TestNotificationRuleResponseObject, error) {
	raw, err := json.Marshal(req.Body.Data)
	if err != nil {
		return nil, notificationruleapi.InvalidInput(errcode.Update, "data is not valid JSON")
	}
	data, err := notificationruleapi.TestData(raw)
	if err != nil {
		return nil, err
	}
	message, err := h.tester.TestRule(ctx, ruleID(req.NotificationRuleId), data)
	if err != nil {
		return nil, err
	}
	return gen.TestNotificationRule200JSONResponse{Message: message}, nil
}

func ruleID(id openapi_types.UUID) entity.NotificationRuleID {
	return entity.NewID[entity.NotificationRuleKind](id)
}

func channelID(id openapi_types.UUID) entity.NotificationChannelID {
	return entity.NewID[entity.NotificationChannelKind](id)
}

func updateInput(b gen.UpdateNotificationRuleInput) notificationrule.UpdateInput {
	return notificationrule.UpdateInput{Name: b.Name, Description: b.Description, MessageTemplate: b.MessageTemplate, Enabled: b.Enabled}
}

func response(v notificationrule.Rule) gen.NotificationRule {
	out := gen.NotificationRule{
		Id:              v.ID.UUID(),
		Name:            v.Name,
		Description:     v.Description,
		RuleType:        v.RuleType,
		ChannelId:       v.ChannelID.UUID(),
		MessageTemplate: v.MessageTemplate,
		Enabled:         v.Enabled,
		CreatedAt:       v.CreatedAt,
		UpdatedAt:       v.UpdatedAt,
	}
	if v.CreatedBy != nil {
		id := v.CreatedBy.UUID()
		out.CreatedBy = &id
	}
	return out
}

func payload(res query.Partial[entity.NotificationRuleID, notificationrule.Rule]) gen.PartialBulkNotificationRulePayload {
	out := gen.PartialBulkNotificationRulePayload{
		Successes: make([]gen.NotificationRule, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: notificationruleapi.FailureMessage(f.Err)})
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.NotificationRuleOrderBy) ([]query.Order[notificationrule.OrderField], error) {
	out := make([]query.Order[notificationrule.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field notificationrule.OrderField
			dir   *gen.OrderDirection
		}{
			{notificationrule.OrderCreatedAt, k.CreatedAt}, {notificationrule.OrderUpdatedAt, k.UpdatedAt},
			{notificationrule.OrderName, k.Name},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(notificationruleapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[notificationrule.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}
