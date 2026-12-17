package sessiongroup

import (
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// Direction is how the sessions of a group are spread over the agents, as the database stores it.
type Direction string

// The placement directions.
const (
	DirectionSpread Direction = "spread"
	DirectionPack   Direction = "pack"
	DirectionNone   Direction = "none"
)

// Valid reports whether d is one of the directions.
func (d Direction) Valid() bool {
	switch d {
	case DirectionSpread, DirectionPack, DirectionNone:
		return true
	}
	return false
}

// Enforcement is whether the direction is a hard condition, as the database stores it.
type Enforcement string

// The placement enforcements.
const (
	EnforcementPreferred Enforcement = "preferred"
	EnforcementStrict    Enforcement = "strict"
)

// Valid reports whether e is one of the enforcements.
func (e Enforcement) Valid() bool {
	switch e {
	case EnforcementPreferred, EnforcementStrict:
		return true
	}
	return false
}

// SessionGroup is a session group as the layers exchange it.
type SessionGroup struct {
	ID        entity.SessionGroupID
	ProjectID entity.ProjectID
	// DomainID is the domain of the project.
	DomainID    entity.DomainID
	OwnerUserID entity.UserID
	Direction   Direction
	Enforcement Enforcement
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// DeletedAt is the time the replica group that owns the group ended.
	DeletedAt *time.Time
}

// Type is the entity type of a session group.
func Type() entity.Type { return entity.SessionGroupKind{}.Type() }

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// CreateInput is the input of a create. The owner is the acting user.
type CreateInput struct {
	ProjectID   entity.ProjectID
	Direction   Direction
	Enforcement Enforcement
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if !in.Direction.Valid() {
		return invalid(errcode.Create, fmt.Sprintf("placement direction %q is not spread, pack or none", string(in.Direction)))
	}
	if !in.Enforcement.Valid() {
		return invalid(errcode.Create, fmt.Sprintf("placement enforcement %q is not preferred or strict", string(in.Enforcement)))
	}
	return nil
}

// UpdateInput is the input of an update. A field left out stays; at least one is set.
type UpdateInput struct {
	Direction   *Direction
	Enforcement *Enforcement
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool { return in.Direction == nil && in.Enforcement == nil }

// Validate checks the input: at least one field, each a value of its enum.
func (in UpdateInput) Validate() error {
	switch {
	case in.IsEmpty():
		return invalid(errcode.Update, "set the placement direction or the placement enforcement")
	case in.Direction != nil && !in.Direction.Valid():
		return invalid(errcode.Update, fmt.Sprintf("placement direction %q is not spread, pack or none", string(*in.Direction)))
	case in.Enforcement != nil && !in.Enforcement.Valid():
		return invalid(errcode.Update, fmt.Sprintf("placement enforcement %q is not preferred or strict", string(*in.Enforcement)))
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each session group once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.SessionGroupID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no session group is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d session groups are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.SessionGroupID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("session group %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// PurgeBlocked is the conflict of a purge of a session group that a replica group owns.
func PurgeBlocked() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).WithMsg("a replica group owns the session group")
}

// SessionFilter is the filter of the related sessions: the fields of the session search that a
// relation reads, with the enum conditions in the stored values (lower case).
type SessionFilter struct {
	EntityID          *query.UUIDFilter
	Name              *query.StringFilter
	Kind              *query.EnumFilter[string]
	IsPreemptible     *bool
	Tag               *query.StringFilter
	State             *query.EnumFilter[string]
	DesiredState      *query.EnumFilter[string]
	Result            *query.EnumFilter[string]
	NetworkType       *query.EnumFilter[string]
	NetworkID         *query.UUIDFilter
	ProjectID         *query.UUIDFilter
	UserID            *query.UUIDFilter
	ResourceGroupID   *query.UUIDFilter
	SessionGroupID    *query.UUIDFilter
	ReplicaID         *query.UUIDFilter
	RequestedStartsAt *query.TimeFilter
	StartedAt         *query.TimeFilter
	TerminatedAt      *query.TimeFilter
	CreatedAt         *query.TimeFilter
	UpdatedAt         *query.TimeFilter
	Tier              *query.IntFilter
	Priority          *query.IntFilter
	ClusterSize       *query.IntFilter
	BatchTimeoutSec   *query.IntFilter
}

// Filter is the filter of the session group search. The conditions that are set apply
// together, and And, Or and Not nest filters.
type Filter struct {
	EntityID    *query.UUIDFilter
	ProjectID   *query.UUIDFilter
	OwnerUserID *query.UUIDFilter
	Direction   *query.EnumFilter[Direction]
	Enforcement *query.EnumFilter[Enforcement]
	CreatedAt   *query.TimeFilter
	UpdatedAt   *query.TimeFilter
	DeletedAt   *query.TimeFilter
	Labels      *query.EntityLabelRelationFilter
	// Sessions are the sessions of the group.
	Sessions *query.Relation[SessionFilter]

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the session group search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
)

// SearchInput is the input of a session group search.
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
	ScopeUser
)

// Scope is a domain, a project or a user the search is limited to.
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

// UserScope returns the scope of a user.
func UserScope(id entity.UserID) Scope { return Scope{Kind: ScopeUser, ID: id.Runtime()} }
