package credential

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Link is one credential and one container registry server, the two ends of a relation. The
// credential identifies the relation: it serves at most one server.
type Link struct {
	CredentialID entity.CredentialID
	RegistryID   entity.ContainerRegistryID
}

// Ends are the two entities the permission is asked of for a pair.
func (l Link) Ends() [2]entity.RuntimeID {
	return [2]entity.RuntimeID{l.CredentialID.Runtime(), l.RegistryID.Runtime()}
}

func registryType() entity.Type { return entity.ContainerRegistryKind{}.Type() }

func linkOperation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// LinkOperation is the link of one credential and one server. The permission is asked of both ends.
func LinkOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: linkOperation(rbac.PermissionCreate, "link_credential_container_registry", errcode.Create)}
}

// UnlinkOperation is the unlink of one credential and one server, a purge of the relation row.
// It is the permission of a soft delete.
func UnlinkOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: linkOperation(rbac.PermissionSoftDelete, "unlink_credential_container_registry", errcode.Purge)}
}

// BulkGetLinksOperation is the read of the relations of several pairs, which the `node` of a
// relation asks.
func BulkGetLinksOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: linkOperation(rbac.PermissionRead, "bulk_get_credential_container_registries", errcode.Read)}
}

// CheckCredentialLinkable returns a conflict for a credential whose purge is requested or
// under way.
func CheckCredentialLinkable(code errcode.Operation, state lifecycle.State, desired lifecycle.DesiredState) error {
	if desired == lifecycle.DesiredPurged || state == lifecycle.StatePurging {
		return errcode.NewEntity(Type(), code, errcode.Conflict).WithMsg("the purge of the credential is requested or under way")
	}
	return nil
}

// CheckRegistryLinkable returns a conflict for a server whose purge is requested or under way.
func CheckRegistryLinkable(code errcode.Operation, state lifecycle.State, desired lifecycle.DesiredState) error {
	if desired == lifecycle.DesiredPurged || state == lifecycle.StatePurging {
		return errcode.NewEntity(Type(), code, errcode.Conflict).WithMsg("the purge of the container registry is requested or under way")
	}
	return nil
}

// CheckKindAccepted returns invalid input for a credential of a kind the server type does not
// take. types are the credential kinds of the type.
func CheckKindAccepted(kind, registryType string, types []string) error {
	for _, t := range types {
		if t == kind {
			return nil
		}
	}
	return invalid(errcode.Create, fmt.Sprintf("a container registry of the type %q does not take a credential of the kind %q", registryType, kind))
}

// ServesAnother is the conflict of a link of a credential that serves another server.
func ServesAnother() error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.Conflict).WithMsg("the credential serves another container registry already")
}

// AlreadyLinked is the conflict of a link of a pair that is related already.
func AlreadyLinked() error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.Conflict).WithMsg("the credential serves the container registry already")
}

// NotLinked is the miss of a pair that is not related, in the operation code.
func NotLinked(code errcode.Operation) error {
	return errcode.NewEntity(Type(), code, errcode.NotFound).WithMsg("the credential does not serve the container registry")
}

// CredentialNotFound is the miss of a credential that does not exist.
func CredentialNotFound(code errcode.Operation, id entity.CredentialID) error {
	return errcode.NewEntity(Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("credential %s does not exist", id))
}

// RegistryNotFound is the miss of a server that does not exist.
func RegistryNotFound(code errcode.Operation, id entity.ContainerRegistryID) error {
	return errcode.NewEntity(Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("container registry %s does not exist", id))
}
