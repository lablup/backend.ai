package domain

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// RegistryFilter is the filter of the relations of domains and container registries. The
// conditions that are set apply together, and And, Or and Not nest filters. The list under
// a domain and the conditions of a relation filter set no And, Or or Not.
type RegistryFilter struct {
	DomainID   *query.UUIDFilter
	RegistryID *query.UUIDFilter

	And []RegistryFilter
	Or  []RegistryFilter
	Not []RegistryFilter
}

// IsEmpty reports whether the filter sets no condition: a UUID filter with no operator is
// none.
func (f RegistryFilter) IsEmpty() bool {
	return !hasOperator(f.DomainID) && !hasOperator(f.RegistryID) && f.And == nil && f.Or == nil && f.Not == nil
}

func hasOperator(f *query.UUIDFilter) bool {
	return f != nil && (f.Equals != nil || f.NotEquals != nil || f.In != nil || f.NotIn != nil)
}

// RegistryRelationFilter is the condition of a domain search on the relations under the
// domain. Some, Every and None take a filter that holds at least one condition. Every holds
// for a domain with no relation. Exists true matches a domain with a relation and false one
// with none.
type RegistryRelationFilter struct {
	Some   *RegistryFilter
	Every  *RegistryFilter
	None   *RegistryFilter
	Exists *bool
}

// RegistrySearchInput is the input of the search of the relations of every domain.
type RegistrySearchInput struct {
	Filter RegistryFilter
	Page   query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// RegistryListInput is the input of the list of the relations under several domains. Each
// domain has its own page: Filter, Page and Skip apply to each of them.
type RegistryListInput struct {
	Domains []entity.DomainID
	Filter  RegistryFilter
	Page    query.Page
	Skip    query.Skip
}

// RegistryList is the page of the relations under one domain.
type RegistryList struct {
	DomainID entity.DomainID
	Page     query.Result[RegistryRelation]
}

// SearchRegistriesOperation is the global search of the relations of domains and container
// registries.
func SearchRegistriesOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_domain_container_registries", errcode.Search)}
}

// ListRegistriesOperation is the list of the relations under several domains. The permission
// is asked of each domain and of the registry of each relation.
func ListRegistriesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_domain_container_registries", errcode.Search)}
}

// OffsetPage returns Page.
func (in RegistrySearchInput) OffsetPage() query.Page { return in.Page }
