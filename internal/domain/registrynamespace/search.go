package registrynamespace

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	EntityID         *query.UUIDFilter
	RegistryID       *query.UUIDFilter
	Namespace        *query.StringFilter
	HasWebhookSecret *bool
	IsGlobal         *bool
	State            *query.EnumFilter[lifecycle.State]
	DesiredState     *query.EnumFilter[lifecycle.DesiredState]
	CreatedAt        *query.TimeFilter
	UpdatedAt        *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// HasState reports whether the filter or a filter nested in it names State. A search with no
// such condition returns the ready namespaces only.
func (f Filter) HasState() bool {
	if f.State != nil {
		return true
	}
	for _, list := range [][]Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if n.HasState() {
				return true
			}
		}
	}
	return false
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderNamespace
	OrderIsGlobal
)

// SearchInput is the input of the global search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// GroupField is a field the aggregate groups by.
type GroupField int

// The group fields.
const (
	GroupRegistryID GroupField = iota
	GroupState
)

// AggregatePart is the part of a group an aggregate orders by: a key of a group field, or
// the number of namespaces of a group.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartRegistryID AggregatePart = iota
	PartState
	PartCount
)

// AggregateInput is the input of the global aggregate. The filter is that of the search.
type AggregateInput struct {
	Filter Filter
	// GroupBy lists the group fields. Nil is no group: the answer is the total only.
	GroupBy []query.Group[GroupField]
	// Order lists the order keys of the groups, the first key first.
	Order []query.Order[AggregatePart]
	// Limit is the number of groups; nil is query.DefaultLimit.
	Limit *int
}

// Scope is one scope of the scoped search: a domain or a project. Make it with DomainScope or
// ProjectScope.
type Scope struct {
	id entity.RuntimeID
}

// Runtime returns the scope as an entity id.
func (s Scope) Runtime() entity.RuntimeID { return s.id }

// DomainScope is the scope of a domain: the namespaces related to its projects.
func DomainScope(id entity.DomainID) Scope { return Scope{id: id.Runtime()} }

// ProjectScope is the scope of a project.
func ProjectScope(id entity.ProjectID) Scope { return Scope{id: id.Runtime()} }

// RegistryListInput is the input of the list of the namespaces under several servers: the
// filter, the order, the page and the skip apply to each server on its own.
type RegistryListInput struct {
	Registries []entity.ContainerRegistryID
	SearchInput
}

// RegistryList is the page of the namespaces under one server.
type RegistryList struct {
	RegistryID entity.ContainerRegistryID
	Page       query.Result[Namespace]
}

// CredentialListInput is the input of the list of the namespaces under several credentials.
type CredentialListInput struct {
	Credentials []entity.CredentialID
	SearchInput
}

// CredentialList is the page of the namespaces one credential reaches.
type CredentialList struct {
	CredentialID entity.CredentialID
	Page         query.Result[Namespace]
}
