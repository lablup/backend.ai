package domain

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// RegistryRelation is one domain and one container registry, the two ends of a relation.
type RegistryRelation struct {
	DomainID   entity.DomainID
	RegistryID entity.ContainerRegistryNamespaceID
}

// ValidateRegistryRelations checks the pairs of a partial bulk link or unlink: at least one,
// at most MaxBulkItems, each pair once. code is the operation of the error.
func ValidateRegistryRelations(code errcode.Operation, items []RegistryRelation) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), code, errcode.InvalidInput).WithMsg(msg)
	}
	if len(items) == 0 {
		return invalid("at least one relation is needed")
	}
	if len(items) > MaxBulkItems {
		return invalid(fmt.Sprintf("%d relations, over the limit %d", len(items), MaxBulkItems))
	}
	seen := make(map[RegistryRelation]struct{}, len(items))
	for _, item := range items {
		if _, ok := seen[item]; ok {
			return invalid(fmt.Sprintf("domain %s and container registry %s are named twice", item.DomainID, item.RegistryID))
		}
		seen[item] = struct{}{}
	}
	return nil
}

// Ends are the two entities the permission is asked of for a pair: the domain and the registry.
func (r RegistryRelation) Ends() [2]entity.RuntimeID {
	return [2]entity.RuntimeID{r.DomainID.Runtime(), r.RegistryID.Runtime()}
}

// LinkRegistryOperation is the link of one domain and one container registry. The permission
// is asked of both ends.
func LinkRegistryOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionCreate, "link_domain_container_registry", errcode.Create)}
}

// UnlinkRegistryOperation is the unlink of one domain and one container registry, a purge of
// the relation row. The permission is asked of both ends, and it is the permission of a soft
// delete.
func UnlinkRegistryOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionSoftDelete, "unlink_domain_container_registry", errcode.Purge)}
}

// BulkGetRegistriesOperation is the read of the relations of several pairs, which the
// `node` of a relation asks. The permission is asked of both ends of each pair.
func BulkGetRegistriesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_domain_container_registries", errcode.Read)}
}

// PartialBulkLinkRegistriesOperation is the partial bulk link of domains and container
// registries. The permission is asked of the domain and of the registry of each pair.
func PartialBulkLinkRegistriesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionCreate, "partial_bulk_link_domain_container_registries", errcode.Create)}
}

// PartialBulkUnlinkRegistriesOperation is the partial bulk unlink of domains and container
// registries, a purge of the relation rows. The permission is asked of the domain and of the
// registry of each pair, and it is the permission of a soft delete.
func PartialBulkUnlinkRegistriesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_unlink_domain_container_registries", errcode.Purge)}
}
