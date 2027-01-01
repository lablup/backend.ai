package chatconnection

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// RevealAPIKeyOperation is the read of the API key of a connection: an update of its user, by
// that user, so that it is recorded. Its audit entry names it a read.
func RevealAPIKeyOperation() rbac.SingleOp {
	return ownerOperation("reveal_chat_connection_api_key", errcode.Read)
}
