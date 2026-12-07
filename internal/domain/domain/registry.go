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
	RegistryID entity.ContainerRegistryID
}

// RegistryRelationsInput names the relations a create or a purge acts on.
type RegistryRelationsInput struct {
	// Items are the pairs, at least one and at most MaxBulkItems, each pair once.
	Items []RegistryRelation
}

// Validate checks the count and that each pair is named once. code is the operation of
// the error.
func (in RegistryRelationsInput) Validate(code errcode.Operation) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), code, errcode.InvalidInput).WithMsg(msg)
	}
	if len(in.Items) == 0 {
		return invalid("at least one relation is needed")
	}
	if len(in.Items) > MaxBulkItems {
		return invalid(fmt.Sprintf("%d relations, over the limit %d", len(in.Items), MaxBulkItems))
	}
	seen := make(map[RegistryRelation]struct{}, len(in.Items))
	for _, item := range in.Items {
		if _, ok := seen[item]; ok {
			return invalid(fmt.Sprintf("domain %s and container registry %s are named twice", item.DomainID, item.RegistryID))
		}
		seen[item] = struct{}{}
	}
	return nil
}

// Ends are the entities the permission is asked of: each domain and each registry named.
func (in RegistryRelationsInput) Ends() []entity.RuntimeID {
	ends := make([]entity.RuntimeID, 0, 2*len(in.Items))
	for _, item := range in.Items {
		ends = append(ends, item.DomainID.Runtime(), item.RegistryID.Runtime())
	}
	return ends
}

// CreateRegistryRelationsOperation is the create of relations between domains and container
// registries. The permission is asked of every domain and every registry named.
func CreateRegistryRelationsOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionCreate, "create_relation", errcode.Create)}
}

// PurgeRegistryRelationsOperation is the purge of relations between domains and container
// registries. The permission is asked of every domain and every registry named, and it is
// the permission of a soft delete, as in the Python manager.
func PurgeRegistryRelationsOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionSoftDelete, "purge_relation", errcode.SoftDelete)}
}
