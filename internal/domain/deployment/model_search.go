package deployment

import (
	"reflect"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ModelFilter is the filter of the model deployment search. The conditions that are set apply
// together, and And, Or and Not nest filters.
type ModelFilter struct {
	EntityID  *query.UUIDFilter
	CreatedAt *query.TimeFilter
	// Deployment holds the conditions on the deployment the model deployment owns. The search
	// takes its columns only: no EntityID, CreatedAt, ManagedBy, relation or nested filter.
	Deployment Filter
	// CurrentRevision is the relation to the model revision of the current revision of the
	// deployment.
	CurrentRevision *query.Relation[ModelRevisionFilter]

	And []ModelFilter
	Or  []ModelFilter
	Not []ModelFilter
}

// ModelRevisionFilter is the filter on a model revision.
type ModelRevisionFilter struct {
	ModelVFolderID   *query.UUIDFilter
	RuntimeVariantID *query.UUIDFilter
}

// HasDeployment reports whether the filter has a condition on the deployment.
func (f ModelFilter) HasDeployment() bool { return !reflect.ValueOf(f.Deployment).IsZero() }

// ModelSearchInput is the input of a search of model deployments. The order fields are those of
// the deployment search; the name, the state and the update and termination times are those of
// the owned deployment.
type ModelSearchInput struct {
	Filter ModelFilter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in ModelSearchInput) OffsetPage() query.Page { return in.Page }

// ModelAggregateInput is the input of an aggregate of model deployments. It is AggregateInput
// with the filter of the model deployment search.
type ModelAggregateInput struct {
	Filter  ModelFilter
	GroupBy []query.Group[GroupField]
	Order   []query.Order[AggregatePart]
	Limit   *int
}

// SearchModelOperation is the search of the model deployments of the whole table.
func SearchModelOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: modelOperation(rbac.PermissionRead, "search_model_deployments", errcode.Search)}
}

// ScopedSearchModelOperation is the search of the model deployments of scopes.
func ScopedSearchModelOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: modelOperation(rbac.PermissionRead, "search_model_deployments", errcode.Search)}
}

// AggregateModelOperation is the aggregate of the model deployments of the whole table.
func AggregateModelOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: modelOperation(rbac.PermissionRead, "aggregate_model_deployments", errcode.Search)}
}

// ScopedAggregateModelOperation is the aggregate of the model deployments of scopes.
func ScopedAggregateModelOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: modelOperation(rbac.PermissionRead, "aggregate_model_deployments", errcode.Search)}
}
