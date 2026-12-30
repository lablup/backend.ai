package ingressgatewaygroup

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// HolderKind is the kind of an entity that may be allowed to use an ingress gateway group: a domain or
// a project.
type HolderKind interface {
	entity.Kind
	entity.DomainKind | entity.ProjectKind
}

// Relation is one domain or project and one ingress gateway group it may use.
type Relation[K HolderKind] struct {
	HolderID              entity.ID[K]
	IngressGatewayGroupID ingressgatewaygroupid.IngressGatewayGroupID
}

// The relations of an ingress gateway group with a domain and with a project.
type (
	// DomainRelation is a relation of an ingress gateway group and a domain.
	DomainRelation = Relation[entity.DomainKind]
	// ProjectRelation is a relation of an ingress gateway group and a project.
	ProjectRelation = Relation[entity.ProjectKind]
)

// Ends are the domain or project and the ingress gateway group of the relation.
func (r Relation[K]) Ends() []entity.RuntimeID {
	return []entity.RuntimeID{r.HolderID.Runtime(), r.IngressGatewayGroupID.Runtime()}
}

// LinkOperation is the link of a domain or a project with an ingress gateway group: the global CREATE of
// ingress gateway groups.
func LinkOperation[K HolderKind]() rbac.GlobalOp {
	var k K
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "link_"+string(k.Type())+"_ingress_gateway_group", errcode.Create)}
}

// UnlinkOperation is the unlink, a purge of the relation row: the global SOFT_DELETE of ingress gateway
// groups.
func UnlinkOperation[K HolderKind]() rbac.GlobalOp {
	var k K
	return rbac.GlobalOp{Operation: operation(rbac.PermissionSoftDelete, "unlink_"+string(k.Type())+"_ingress_gateway_group", errcode.Purge)}
}
