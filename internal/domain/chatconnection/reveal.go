package chatconnection

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// RevealAPIKeyOperation is the read of the API key of a connection: an update of its user, so that
// it is recorded. Its audit entry names it a read.
func RevealAPIKeyOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "reveal_chat_connection_api_key", errcode.Read)}
}
