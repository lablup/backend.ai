package agent

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// MaxResourceScopes is the number of agents or resource groups one scoped request names.
const MaxResourceScopes = 100

// ResourceSearchOperation is the global search of the agent resources: the global search of
// the agents.
func ResourceSearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_agent_resources", errcode.Search)}
}

// ResourceScopedSearchOperation is the search within agents: the READ of each agent.
func ResourceScopedSearchOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "scoped_search_agent_resources", errcode.Search)}
}

// ResourceScopedGroupOperation is the aggregate within a resource group: the bit for the agent
// type in the group.
func ResourceScopedGroupOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "scoped_aggregate_agent_resources", errcode.Search)}
}

// ResourceFilter is the filter of the agent resource search. The conditions that are set apply
// together. Status, Schedulable and ResourceGroupID are the fields of the agent the resource
// belongs to; they take equals and in only.
type ResourceFilter struct {
	FieldID         *query.UUIDFilter
	SlotName        *query.StringFilter
	AgentID         *query.UUIDFilter
	ResourceGroupID *query.UUIDFilter
	Status          *query.EnumFilter[Status]
	Schedulable     *bool
	Capacity        *query.DecimalFilter
	Prereserved     *query.DecimalFilter
	Reserved        *query.DecimalFilter
	Used            *query.DecimalFilter

	And []ResourceFilter
	Or  []ResourceFilter
	Not []ResourceFilter
}

// ResourceOrderField is a field the agent resource search sorts by.
type ResourceOrderField int

// The order fields.
const (
	ResourceOrderSlotName ResourceOrderField = iota
)

// ResourceSearchInput is the input of the global search of the agent resources.
type ResourceSearchInput struct {
	Filter ResourceFilter
	Order  []query.Order[ResourceOrderField]
	Page   query.Page
	Skip   query.Skip
}

// ResourceScopedSearchInput is the input of the search within agents.
type ResourceScopedSearchInput struct {
	Agents []entity.AgentID
	ResourceSearchInput
}

// ResourcePage is one page of agent resources.
type ResourcePage = query.Result[Resource]

// ResourceGroupField is a field the agent resource aggregate groups by.
type ResourceGroupField int

// The group fields. Resource group is the group of the agent of the resource.
const (
	ResourceGroupSlotName ResourceGroupField = iota
	ResourceGroupAgent
	ResourceGroupResourceGroup
)

// ResourceMeasure is the column an aggregate measures.
type ResourceMeasure int

// The measures, in the order of the values of an aggregate.
const (
	MeasureCapacity ResourceMeasure = iota
	MeasurePrereserved
	MeasureReserved
	MeasureUsed
)

// ResourceAggregatePart is the part of a group an aggregate orders by: a group field, the
// count, or a measure with min, max or sum.
type ResourceAggregatePart struct {
	// Group is the group field; set when Count is false and Measure is nil.
	Group *ResourceGroupField
	Count bool
	// Measure and By name a measure part.
	Measure *ResourceMeasure
	By      query.AggregateBy
}

// ResourceAggregateInput is the input of the aggregate of the agent resources.
type ResourceAggregateInput struct {
	Filter  ResourceFilter
	GroupBy []query.Group[ResourceGroupField]
	Order   []query.Order[ResourceAggregatePart]
	Limit   *int
	// WithoutNull leaves the group of a null key out of the groups of the id fields.
	WithoutNull bool
}

// ResourceScope names the agent or the resource group a scoped aggregate answers for. Set one.
type ResourceScope struct {
	ResourceGroup *entity.ResourceGroupID
	Agent         *entity.AgentID
}

// Validate checks that one field is set.
func (s ResourceScope) Validate() error {
	if (s.ResourceGroup == nil) == (s.Agent == nil) {
		return Invalid(errcode.Search, "a scope names an agent or a resource group")
	}
	return nil
}

// ScopedResourceAggregateInput is the input of the scoped aggregate: one entry for each scope.
type ScopedResourceAggregateInput struct {
	Scopes []ResourceScope
	ResourceAggregateInput
}

// ScopedResourceAggregate is the answer for one scope. Err is the reason the scope could not
// be answered, and Result is empty then.
type ScopedResourceAggregate struct {
	Scope  ResourceScope
	Err    error
	Result query.AggregateResult
}
