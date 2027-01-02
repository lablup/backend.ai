package network

import (
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// MaxNameLength is the number of characters of the name of a network at most.
const MaxNameLength = 128

// AllowedScope is whose connections the Pods of a network accept.
type AllowedScope string

// The allowed scopes. A network with no scope accepts the connections of its own members only.
const (
	// AllowedIsolated accepts the connections of the members of the network.
	AllowedIsolated AllowedScope = "isolated"
	// AllowedProject accepts the connections of the members of the network and of the other kernels
	// and replicas of its project.
	AllowedProject AllowedScope = "project"
)

// AllowedScopes returns every allowed scope.
func AllowedScopes() []AllowedScope { return []AllowedScope{AllowedIsolated, AllowedProject} }

// Valid reports whether the scope is one of AllowedScopes.
func (a AllowedScope) Valid() bool { return a == AllowedIsolated || a == AllowedProject }

func validScope(op errcode.Operation, a AllowedScope) error {
	if !a.Valid() {
		return invalid(op, fmt.Sprintf("the allowed scope %q is not isolated or project", string(a)))
	}
	return nil
}

// Network is a network as the layers exchange it.
type Network struct {
	ID   entity.NetworkID
	Name string
	// Driver is the default network driver of the resource group the network was created with.
	// It is fixed at the create; a session that joins the network does not check it.
	Driver string
	// AllowedScope is whose connections the network accepts.
	AllowedScope AllowedScope
	ProjectID    entity.ProjectID
	// DomainID is the domain of the project.
	DomainID     entity.DomainID
	State        State
	DesiredState DesiredState
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func validName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("the name has %d characters, not from 1 to %d", n, MaxNameLength))
	}
	return nil
}

// CreateInput is the input of a create. The driver is the default network driver of the
// resource group: the one named, or else the first active resource group of the project (the
// default one first, then by name).
type CreateInput struct {
	ProjectID       entity.ProjectID
	Name            string
	ResourceGroupID *entity.ResourceGroupID
	// AllowedScope is the scope of the network; nil is AllowedIsolated.
	AllowedScope *AllowedScope
}

// Scope returns the allowed scope of the network the input creates.
func (in CreateInput) Scope() AllowedScope {
	if in.AllowedScope == nil {
		return AllowedIsolated
	}
	return *in.AllowedScope
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if err := validName(errcode.Create, in.Name); err != nil {
		return err
	}
	return validScope(errcode.Create, in.Scope())
}

// UpdateInput is the input of an update. A field left out stays; at least one is set.
type UpdateInput struct {
	Name         *string
	AllowedScope *AllowedScope
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool { return in.Name == nil && in.AllowedScope == nil }

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.IsEmpty() {
		return invalid(errcode.Update, "set the name or the allowed scope")
	}
	if in.Name != nil {
		if err := validName(errcode.Update, *in.Name); err != nil {
			return err
		}
	}
	if in.AllowedScope != nil {
		return validScope(errcode.Update, *in.AllowedScope)
	}
	return nil
}

// UpdateItem is the id and the input of one update.
type UpdateItem struct {
	ID    entity.NetworkID
	Input UpdateInput
}

// ItemID returns the id of the item.
func (it UpdateItem) ItemID() entity.NetworkID { return it.ID }

// ItemInput returns the input of the item.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// CheckUpdatable refuses the update of a network whose purge is requested.
func CheckUpdatable(desired DesiredState) error {
	if desired != NoRequest {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("the purge of the network is requested")
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each network once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.NetworkID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no network is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d networks are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.NetworkID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("network %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// ErrNoDriver is the error of a create when the resource group names no network driver.
func ErrNoDriver() error {
	return invalid(errcode.Create, "the resource group names no network driver")
}

// ErrResourceGroupNotUsable is the error of a create that names a resource group that is not an
// active resource group of the project and its domain, or that names no network driver.
func ErrResourceGroupNotUsable() error {
	return invalid(errcode.Create, "the resource group is not an active resource group of the project and its domain, or names no network driver")
}

// ErrOwned is the conflict of an operation on the network a session owns: the session makes it
// with itself and ends it, so the network API does not rename, purge or join it.
func ErrOwned(op errcode.Operation) error {
	return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("the network belongs to a session")
}

// ErrProjectNotReady is the conflict of a create in a project that is not ready.
func ErrProjectNotReady() error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.Conflict).WithMsg("the project is not ready")
}

// ErrProjectNotFound is the error of a create in a project that does not exist.
func ErrProjectNotFound() error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.NotFound).WithMsg("the project does not exist")
}

// ErrCountLimit is the conflict of a create that reaches the max_network_count of the resource
// policy of the project.
func ErrCountLimit() error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.Conflict).WithMsg("the project has the most networks its resource policy allows")
}

// Filter is the filter of the network search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	Driver    *query.StringFilter
	ProjectID *query.UUIDFilter
	State     *query.EnumFilter[State]
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter
	Labels    *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// HasState reports whether the filter or a filter nested in it names State. A search with no
// such condition returns the ready networks only.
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

// OrderField is a field the network search sorts by.
type OrderField int

// The order fields.
const (
	OrderName OrderField = iota
	OrderCreatedAt
	OrderUpdatedAt
)

// SearchInput is the input of a network search.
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

// ScopeKind is the kind of a scope of a scoped search.
type ScopeKind int

// The scope kinds a scoped search takes.
const (
	ScopeDomain ScopeKind = iota
	ScopeProject
)

// Scope is a domain or a project the search is limited to.
type Scope struct {
	Kind ScopeKind
	ID   entity.RuntimeID
}

// Runtime returns the entity id of the scope.
func (s Scope) Runtime() entity.RuntimeID { return s.ID }

// DomainScope returns the scope of a domain.
func DomainScope(id entity.DomainID) Scope { return Scope{Kind: ScopeDomain, ID: id.Runtime()} }

// ProjectScope returns the scope of a project.
func ProjectScope(id entity.ProjectID) Scope { return Scope{Kind: ScopeProject, ID: id.Runtime()} }
