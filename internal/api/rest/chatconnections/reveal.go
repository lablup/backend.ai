package chatconnectionsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/rest/chatconnections/gen"
	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// RevealChatConnectionApiKey returns the stored API key of a connection of the caller. No cache
// keeps the answer.
func (h *Handler) RevealChatConnectionApiKey(ctx context.Context, req gen.RevealChatConnectionApiKeyRequestObject) (gen.RevealChatConnectionApiKeyResponseObject, error) {
	key, err := h.ops.RevealAPIKey(ctx, entity.NewFieldID[chatconnection.Kind](req.ChatConnectionId))
	if err != nil {
		return nil, err
	}
	noStore := "no-store"
	return gen.RevealChatConnectionApiKey200JSONResponse{
		Body:    gen.RevealChatConnectionApiKeyPayload{ApiKey: (*string)(key)},
		Headers: gen.RevealChatConnectionApiKey200ResponseHeaders{CacheControl: &noStore},
	}, nil
}
