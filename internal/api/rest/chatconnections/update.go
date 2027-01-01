package chatconnectionsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/rest/chatconnections/gen"
	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// UpdateChatConnection changes a connection of the caller.
func (h *Handler) UpdateChatConnection(ctx context.Context, req gen.UpdateChatConnectionRequestObject) (gen.UpdateChatConnectionResponseObject, error) {
	c, err := h.ops.Update(ctx, entity.NewFieldID[chatconnection.Kind](req.ChatConnectionId), chatconnection.UpdateInput{
		Name: req.Body.Name, BaseURL: req.Body.BaseUrl, APIKey: chatconnection.APIKeyPatch(req.Body.ApiKey), Model: req.Body.Model,
	})
	if err != nil {
		return nil, err
	}
	return gen.UpdateChatConnection200JSONResponse(response(c)), nil
}

// PurgeChatConnection deletes a connection of the caller.
func (h *Handler) PurgeChatConnection(ctx context.Context, req gen.PurgeChatConnectionRequestObject) (gen.PurgeChatConnectionResponseObject, error) {
	c, err := h.ops.Purge(ctx, entity.NewFieldID[chatconnection.Kind](req.ChatConnectionId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeChatConnection200JSONResponse(response(c)), nil
}
