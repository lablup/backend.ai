package credential

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// CheckOperation is the check of one credential against the registry it serves. The permission
// is the update of the credential: the check replaces its access relation.
func CheckOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "check_credential", errcode.Update)}
}

// ServesNothing is the conflict of a check of a credential that serves no server.
func ServesNothing() error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("the credential serves no container registry")
}

// ServerChanged is the conflict of a check whose credential serves another server than the
// one the check asked.
func ServerChanged() error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("the credential serves another container registry than the one that was checked")
}

// CheckFailed is the bad gateway of a registry that cannot be reached. The response hides the
// reason, as it does for any 5xx; the log keeps it.
func CheckFailed(reason string) error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.BadGateway).WithMsg("the registry failed the check: " + reason)
}

// CheckRefused is the conflict of a registry that refuses the credential.
func CheckRefused() error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("the registry refused the credential")
}
