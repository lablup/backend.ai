package notificationchannelsrest

import (
	"context"
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/notificationchannelapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/notificationchannels/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops    notificationchannelapi.Ops
	tester notificationchannelapi.Tester
}

// Deps are the operations the tag calls.
type Deps struct {
	Ops    notificationchannelapi.Ops
	Tester notificationchannelapi.Tester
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

// AdminCreateNotificationChannel creates a notification channel.
func (h *Handler) AdminCreateNotificationChannel(ctx context.Context, req gen.AdminCreateNotificationChannelRequestObject) (gen.AdminCreateNotificationChannelResponseObject, error) {
	b := req.Body
	settings, err := jsonOf(errcode.Create, "settings", b.Settings)
	if err != nil {
		return nil, err
	}
	in := notificationchannel.CreateInput{
		Name: b.Name, Description: b.Description, Type: b.Type, Settings: settings, Enabled: b.Enabled,
	}
	if b.Secret != nil {
		if in.Secret, err = jsonOf(errcode.Create, "secret", *b.Secret); err != nil {
			return nil, err
		}
	}
	v, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateNotificationChannel201JSONResponse(response(v)), nil
}

// GetNotificationChannel reads one notification channel.
func (h *Handler) GetNotificationChannel(ctx context.Context, req gen.GetNotificationChannelRequestObject) (gen.GetNotificationChannelResponseObject, error) {
	v, err := h.ops.Get(ctx, channelID(req.NotificationChannelId))
	if err != nil {
		return nil, err
	}
	return gen.GetNotificationChannel200JSONResponse(response(v)), nil
}

// UpdateNotificationChannel changes the fields sent.
func (h *Handler) UpdateNotificationChannel(ctx context.Context, req gen.UpdateNotificationChannelRequestObject) (gen.UpdateNotificationChannelResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, channelID(req.NotificationChannelId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateNotificationChannel200JSONResponse(response(v)), nil
}

// PartialBulkUpdateNotificationChannel updates each channel of the items.
func (h *Handler) PartialBulkUpdateNotificationChannel(ctx context.Context, req gen.PartialBulkUpdateNotificationChannelRequestObject) (gen.PartialBulkUpdateNotificationChannelResponseObject, error) {
	items := make([]notificationchannel.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = notificationchannel.UpdateItem{ID: channelID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateNotificationChannel200JSONResponse(payload(res)), nil
}

// PurgeNotificationChannel deletes a channel in the request. A channel a rule uses is a
// conflict.
func (h *Handler) PurgeNotificationChannel(ctx context.Context, req gen.PurgeNotificationChannelRequestObject) (gen.PurgeNotificationChannelResponseObject, error) {
	v, err := h.ops.Purge(ctx, channelID(req.NotificationChannelId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeNotificationChannel200JSONResponse(response(v)), nil
}

// PartialBulkPurgeNotificationChannel purges each channel of the ids.
func (h *Handler) PartialBulkPurgeNotificationChannel(ctx context.Context, req gen.PartialBulkPurgeNotificationChannelRequestObject) (gen.PartialBulkPurgeNotificationChannelResponseObject, error) {
	ids := make([]entity.NotificationChannelID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = channelID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeNotificationChannel200JSONResponse(payload(res)), nil
}

// AdminSearchNotificationChannels reads one page of notification channels.
func (h *Handler) AdminSearchNotificationChannels(ctx context.Context, req gen.AdminSearchNotificationChannelsRequestObject) (gen.AdminSearchNotificationChannelsResponseObject, error) {
	var in notificationchannel.SearchInput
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
	out := gen.NotificationChannelPage{Items: make([]gen.NotificationChannel, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.AdminSearchNotificationChannels200JSONResponse(out), nil
}

// GetNotificationChannelTypes lists the entity extensions of the notification channel.
func (h *Handler) GetNotificationChannelTypes(ctx context.Context, _ gen.GetNotificationChannelTypesRequestObject) (gen.GetNotificationChannelTypesResponseObject, error) {
	types, err := h.ops.Types(ctx)
	if err != nil {
		return nil, err
	}
	out := gen.NotificationChannelTypes{Items: make([]gen.NotificationChannelType, 0, len(types))}
	for _, t := range types {
		out.Items = append(out.Items, typeResponse(t))
	}
	return gen.GetNotificationChannelTypes200JSONResponse(out), nil
}

// AdminEnableNotificationChannelType turns a channel type on.
func (h *Handler) AdminEnableNotificationChannelType(ctx context.Context, req gen.AdminEnableNotificationChannelTypeRequestObject) (gen.AdminEnableNotificationChannelTypeResponseObject, error) {
	name, err := entityext.ParseName(req.Name)
	if err != nil {
		return nil, err
	}
	d, err := h.ops.EnableType(ctx, name)
	if err != nil {
		return nil, err
	}
	return gen.AdminEnableNotificationChannelType200JSONResponse(typeResponse(d)), nil
}

// AdminDisableNotificationChannelType turns a channel type off.
func (h *Handler) AdminDisableNotificationChannelType(ctx context.Context, req gen.AdminDisableNotificationChannelTypeRequestObject) (gen.AdminDisableNotificationChannelTypeResponseObject, error) {
	name, err := entityext.ParseName(req.Name)
	if err != nil {
		return nil, err
	}
	d, err := h.ops.DisableType(ctx, name)
	if err != nil {
		return nil, err
	}
	return gen.AdminDisableNotificationChannelType200JSONResponse(typeResponse(d)), nil
}

// TestNotificationChannel sends a test message through the channel.
func (h *Handler) TestNotificationChannel(ctx context.Context, req gen.TestNotificationChannelRequestObject) (gen.TestNotificationChannelResponseObject, error) {
	if err := h.tester.TestChannel(ctx, channelID(req.NotificationChannelId), req.Body.Message); err != nil {
		return nil, err
	}
	return gen.TestNotificationChannel200JSONResponse{Id: req.NotificationChannelId}, nil
}

func channelID(id openapi_types.UUID) entity.NotificationChannelID {
	return entity.NewID[entity.NotificationChannelKind](id)
}

// jsonOf converts a JSON value of a body to its bytes.
func jsonOf(op errcode.Operation, field string, v gen.JSON) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, notificationchannelapi.InvalidInput(op, field+" is not valid JSON")
	}
	return raw, nil
}

// updateInput converts an update body: a field left out is omitted.
func updateInput(b gen.UpdateNotificationChannelInput) (notificationchannel.UpdateInput, error) {
	in := notificationchannel.UpdateInput{Name: b.Name, Description: b.Description, Enabled: b.Enabled}
	var err error
	if b.Settings != nil {
		if in.Settings, err = jsonOf(errcode.Update, "settings", *b.Settings); err != nil {
			return in, err
		}
	}
	if b.Secret != nil {
		if in.Secret, err = jsonOf(errcode.Update, "secret", *b.Secret); err != nil {
			return in, err
		}
	}
	return in, nil
}

func response(v notificationchannel.Channel) gen.NotificationChannel {
	out := gen.NotificationChannel{
		Id:           v.ID.UUID(),
		Name:         v.Name,
		Description:  v.Description,
		Type:         v.Type,
		Settings:     v.Settings.JSON(),
		SecretFields: v.SecretFields,
		Enabled:      v.Enabled,
		CreatedAt:    v.CreatedAt,
		UpdatedAt:    v.UpdatedAt,
	}
	if out.SecretFields == nil {
		out.SecretFields = []string{}
	}
	if v.CreatedBy != nil {
		id := v.CreatedBy.UUID()
		out.CreatedBy = &id
	}
	return out
}

func typeResponse(d entityext.Description) gen.NotificationChannelType {
	out := gen.NotificationChannelType{
		Name:           string(d.Name),
		Enabled:        d.Enabled,
		SettingsSchema: d.SettingsSchema,
		SecretFields:   d.SecretFields,
		SecretSchema:   d.SecretSchema,
	}
	if out.SecretFields == nil {
		out.SecretFields = []string{}
	}
	if d.SecretSchema == nil {
		out.SecretSchema = json.RawMessage(`{}`)
	}
	return out
}

func payload(res query.Partial[entity.NotificationChannelID, notificationchannel.Channel]) gen.PartialBulkNotificationChannelPayload {
	out := gen.PartialBulkNotificationChannelPayload{
		Successes: make([]gen.NotificationChannel, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: notificationchannelapi.FailureMessage(f.Err)})
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.NotificationChannelOrderBy) ([]query.Order[notificationchannel.OrderField], error) {
	out := make([]query.Order[notificationchannel.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field notificationchannel.OrderField
			dir   *gen.OrderDirection
		}{
			{notificationchannel.OrderCreatedAt, k.CreatedAt}, {notificationchannel.OrderUpdatedAt, k.UpdatedAt},
			{notificationchannel.OrderName, k.Name},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(notificationchannelapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[notificationchannel.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}
