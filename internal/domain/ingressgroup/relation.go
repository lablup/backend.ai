package ingressgroup

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// HolderKind is the kind of an entity that may be allowed to use an ingress group: a domain or
// a project.
type HolderKind interface {
	entity.Kind
	entity.DomainKind | entity.ProjectKind
}

// Relation is one domain or project and one ingress group it may use.
type Relation[K HolderKind] struct {
	HolderID       entity.ID[K]
	IngressGroupID ingressgroupid.IngressGroupID
}

// The relations of an ingress group with a domain and with a project.
type (
	// DomainRelation is a relation of an ingress group and a domain.
	DomainRelation = Relation[entity.DomainKind]
	// ProjectRelation is a relation of an ingress group and a project.
	ProjectRelation = Relation[entity.ProjectKind]
)

// Ends are the domain or project and the ingress group of the relation.
func (r Relation[K]) Ends() []entity.RuntimeID {
	return []entity.RuntimeID{r.HolderID.Runtime(), r.IngressGroupID.Runtime()}
}

// LinkOperation is the link of a domain or a project with an ingress group: the global CREATE of
// ingress groups.
func LinkOperation[K HolderKind]() rbac.GlobalOp {
	var k K
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "link_"+string(k.Type())+"_ingress_group", errcode.Create)}
}

// UnlinkOperation is the unlink, a purge of the relation row: the global SOFT_DELETE of ingress
// groups.
func UnlinkOperation[K HolderKind]() rbac.GlobalOp {
	var k K
	return rbac.GlobalOp{Operation: operation(rbac.PermissionSoftDelete, "unlink_"+string(k.Type())+"_ingress_group", errcode.Purge)}
}
