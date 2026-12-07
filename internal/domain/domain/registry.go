package domain

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// RegistryRelationsInput sets the container registries a domain is related to.
type RegistryRelationsInput struct {
	DomainID entity.DomainID
	// RegistryIDs are all the registries the domain is related to afterwards. An empty
	// list unrelates every registry.
	RegistryIDs []entity.ContainerRegistryID
}

// Validate checks that each registry is named once.
func (in RegistryRelationsInput) Validate() error {
	seen := make(map[entity.ContainerRegistryID]struct{}, len(in.RegistryIDs))
	for _, id := range in.RegistryIDs {
		if _, ok := seen[id]; ok {
			return errcode.NewEntity(Type(), errcode.Update, errcode.InvalidInput).WithMsg(fmt.Sprintf("container registry %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// Ends are the entities the permission is asked of: the domain and each registry named.
func (in RegistryRelationsInput) Ends() []entity.RuntimeID {
	ends := make([]entity.RuntimeID, 0, 1+len(in.RegistryIDs))
	ends = append(ends, in.DomainID.Runtime())
	for _, id := range in.RegistryIDs {
		ends = append(ends, id.Runtime())
	}
	return ends
}

// RegistryRelationChange is what an update of the registry relations changed.
type RegistryRelationChange struct {
	Linked   []entity.ContainerRegistryID
	Unlinked []entity.ContainerRegistryID
}

// UpdateRegistryRelationsOperation is the update of the registries of one domain. The
// permission is asked of the domain and of each registry named.
func UpdateRegistryRelationsOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionUpdate, "update_domain_container_registry_relations", errcode.Update)}
}
