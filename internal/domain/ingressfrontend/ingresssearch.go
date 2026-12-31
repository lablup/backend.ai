package ingressfrontend

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// IngressFilter is the filter of an ingress search. The conditions that are set apply together,
// and And, Or and Not nest filters.
type IngressFilter struct {
	// TargetEntityType is the type of the target, `session` or `deployment`.
	TargetEntityType *query.StringFilter
	// AppName is the app of a session. An ingress of a deployment has none.
	AppName *query.StringFilter
	// TargetPort is the port of a deployment. An ingress of a session, and one of the first port,
	// has none.
	TargetPort *query.IntFilter
	CreatedAt  *query.TimeFilter

	And []IngressFilter
	Or  []IngressFilter
	Not []IngressFilter
}

// IngressOrderField is a field an ingress search sorts by.
type IngressOrderField int

// The order fields.
const (
	IngressOrderCreatedAt IngressOrderField = iota
)

// IngressSearchInput is the input of an ingress search.
type IngressSearchInput struct {
	Filter IngressFilter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[IngressOrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// AdminSearchIngressesOperation is the search of all ingresses: a superadmin or a monitor.
func AdminSearchIngressesOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: rbac.Operation{
		EntityType: ingress.Kind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "search_ingresses", CodeOperation: errcode.Search,
	}}
}

// SearchIngressesOfProjectOperation is the search of the ingresses of one project: the READ of
// the project, then of each ingress.
func SearchIngressesOfProjectOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: entity.ProjectKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "search_ingresses", CodeOperation: errcode.Search,
	}}
}

// SearchIngressesOfTargetOperation is the search of the ingresses of one session or deployment
// of the type target: the READ of the target, then of each ingress.
func SearchIngressesOfTargetOperation(target entity.Type) rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: target, Permission: rbac.PermissionRead,
		ActionName: "search_ingresses", CodeOperation: errcode.Search,
	}}
}
