package resolver

import (
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/chatconnection"
)

// chatConnectionUpdateInput converts the update input: apiKey and model keep the difference of
// left out and null.
func chatConnectionUpdateInput(in gen.UpdateChatConnectionInput) chatconnection.UpdateInput {
	return chatconnection.UpdateInput{
		Name: in.Name, BaseURL: in.BaseURL,
		APIKey: chatconnection.APIKeyPatch(omittedPatch(in.APIKey)), Model: omittedPatch(in.Model),
	}
}
