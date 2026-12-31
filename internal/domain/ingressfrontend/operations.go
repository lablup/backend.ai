package ingressfrontend

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// CreateOperation is the add of a frontend to an ingress: the UPDATE of the ingress.
func CreateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: ingressfrontendid.Kind{}.FieldType(), Permission: rbac.PermissionUpdate,
		ActionName: "create_ingress_frontend", CodeOperation: errcode.Create,
	}}
}

// CreateIngressOperation is the create of an ingress of a deployment as the deployment decides
// it: its UPDATE. CreateIngressInProjectOperation is the other half.
func CreateIngressOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.DeploymentKind{}.Type(), Permission: rbac.PermissionUpdate,
		ActionName: "create_deployment_ingress", CodeOperation: errcode.Create,
	}}
}

// CreateSessionIngressOperation is the create of an ingress of a session as the session decides
// it: its UPDATE. session.CreateIngressOperation is the other half.
func CreateSessionIngressOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.SessionKind{}.Type(), Permission: rbac.PermissionUpdate,
		ActionName: "create_session_ingress", CodeOperation: errcode.Create,
	}}
}

// AddToIngressOperation is the UPDATE of the ingress of the first port, which a create of an
// ingress of a deployment with no target port adds its addresses to.
func AddToIngressOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: ingress.Kind{}.Type(), Permission: rbac.PermissionUpdate,
		ActionName: "create_deployment_ingress", CodeOperation: errcode.Create,
	}}
}

// CreateIngressInProjectOperation is the CREATE of an ingress in the project of the deployment,
// which a create of an ingress of a deployment and a create of a deployment ask.
func CreateIngressInProjectOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: rbac.Operation{
		EntityType: ingress.Kind{}.Type(), Permission: rbac.PermissionCreate,
		ActionName: "create_deployment_ingress", CodeOperation: errcode.Create,
	}}
}

// UpdateOperation is the change of the name and port of a frontend: the UPDATE of its ingress.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: ingressfrontendid.Kind{}.FieldType(), Permission: rbac.PermissionUpdate,
		ActionName: "update_ingress_frontend", CodeOperation: errcode.Update,
	}}
}

// MoveOperation is the move of a frontend to another ingress gateway group: the UPDATE of its ingress.
func MoveOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: ingressfrontendid.Kind{}.FieldType(), Permission: rbac.PermissionUpdate,
		ActionName: "move_ingress_frontend", CodeOperation: errcode.Update,
	}}
}

// PurgeOperation is the release of a frontend: the UPDATE of its ingress.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: ingressfrontendid.Kind{}.FieldType(), Permission: rbac.PermissionUpdate,
		ActionName: "purge_ingress_frontend", CodeOperation: errcode.Purge,
	}}
}

// PurgeIngressOperation is the delete of an ingress: its HARD_DELETE.
func PurgeIngressOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: ingress.Kind{}.Type(), Permission: rbac.PermissionHardDelete,
		ActionName: "purge_ingress", CodeOperation: errcode.Purge,
	}}
}

// The operations of the reads of the frontends. A frontend is read with the READ of its ingress.

// GetOperation is the get of one frontend by id: the READ of its ingress.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: ingressfrontendid.Kind{}.FieldType(), Permission: rbac.PermissionRead,
		ActionName: "get_ingress_frontend", CodeOperation: errcode.Read,
	}}
}

// SearchOfTargetOperation is the search of the frontends of one session or deployment of the
// type target: the READ of the target, then of each ingress.
func SearchOfTargetOperation(target entity.Type) rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: target, Permission: rbac.PermissionRead,
		ActionName: "search_ingress_frontends", CodeOperation: errcode.Search,
	}}
}

// SearchOfGroupOperation is the search of the frontends of one ingress gateway group: the READ of
// the group, then of each ingress.
func SearchOfGroupOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: ingressgatewaygroup.Kind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "search_ingress_frontends", CodeOperation: errcode.Search,
	}}
}

// SearchOfProjectOperation is the search of the frontends of the sessions and deployments of one
// project: the READ of the project, then of each ingress.
func SearchOfProjectOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: entity.ProjectKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "search_ingress_frontends", CodeOperation: errcode.Search,
	}}
}

// GetIngressOperation is the get of one ingress by id: the READ of the ingress.
func GetIngressOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: ingress.Kind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "get_ingress", CodeOperation: errcode.Read,
	}}
}

// BulkGetIngressOperation is the bulk get of the `nodes` read.
func BulkGetIngressOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: ingress.Kind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "bulk_get_ingresses", CodeOperation: errcode.Read,
	}}
}
