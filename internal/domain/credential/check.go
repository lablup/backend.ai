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

// CheckFailed is the error of a registry that cannot be reached, with its reason.
func CheckFailed(reason string) error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Internal).WithMsg("the registry failed the check: " + reason)
}

// CheckRefused is the error of a registry that refuses the credential.
func CheckRefused() error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Internal).WithMsg("the registry refused the credential")
}
