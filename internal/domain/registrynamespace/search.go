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

	// Images, Projects and Labels are the conditions on the images, the project relations and
	// the labels of the namespace.
	Images   *ImageRelationFilter
	Projects *ProjectRelationFilter
	Labels   *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// ImageType is the type of an image as the filter names it, in any case. It holds the values
// of domain/image.Type.
type ImageType string

// ImageFilter is the condition on the images of a namespace. At least one condition is set. A
// filter with no state condition matches the ready images only.
type ImageFilter struct {
	EntityID     *query.UUIDFilter
	NamespaceID  *query.UUIDFilter
	Name         *query.StringFilter
	RegistryHost *query.StringFilter
	Project      *query.StringFilter
	Image        *query.StringFilter
	Tag          *query.StringFilter
	Architecture *query.StringFilter
	ConfigDigest *query.StringFilter
	Accelerators *query.StringFilter
	IsLocal      *bool
	Customized   *bool
	CreatorID    *query.UUIDFilter
	Type         *query.EnumFilter[ImageType]
	DesiredState *query.EnumFilter[lifecycle.DesiredState]
	State        *query.EnumFilter[lifecycle.State]
	LastUsedAt   *query.TimeFilter
	CreatedAt    *query.TimeFilter
	UpdatedAt    *query.TimeFilter
}

// IsEmpty reports whether the filter sets no condition.
func (f ImageFilter) IsEmpty() bool {
	strs := []*query.StringFilter{f.Name, f.RegistryHost, f.Project, f.Image, f.Tag, f.Architecture, f.ConfigDigest, f.Accelerators}
	for _, sf := range strs {
		if sf != nil && !sf.IsEmpty() {
			return false
		}
	}
	return f.EntityID == nil && f.NamespaceID == nil && f.IsLocal == nil && f.Customized == nil && f.CreatorID == nil &&
		f.Type == nil && f.DesiredState == nil && f.State == nil && f.LastUsedAt == nil && f.CreatedAt == nil && f.UpdatedAt == nil
}

// ImageRelationFilter is the condition of the search of a namespace on its images. Some, Every
// and None take a filter that holds at least one condition. Every holds for a namespace with
// no image. Exists true matches a namespace with an image and false one with none.
type ImageRelationFilter struct {
	Some   *ImageFilter
	Every  *ImageFilter
	None   *ImageFilter
	Exists *bool
}

// IsEmpty reports whether the filter sets no flat condition. The conditions of a relation
// filter are the flat ones; And, Or and Not are not read there.
func (f ProjectFilter) IsEmpty() bool {
	return f.NamespaceID == nil && f.ProjectID == nil && f.IsDefault == nil
}

// ProjectRelationFilter is the condition of the search of a namespace on the projects that
// have it. Some, Every and None take a filter that holds at least one flat condition. Every holds
// for a namespace no project has. Exists true matches a namespace a project has and false one
// no project has.
type ProjectRelationFilter struct {
	Some   *ProjectFilter
	Every  *ProjectFilter
	None   *ProjectFilter
	Exists *bool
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
	GroupIsGlobal
	GroupState
)

// AggregatePart is the part of a group an aggregate orders by: a key of a group field, or
// the number of namespaces of a group.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartRegistryID AggregatePart = iota
	PartIsGlobal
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

// DomainScope is the scope of a domain: the namespaces related to the domain.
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
