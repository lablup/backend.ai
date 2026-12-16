package systemsessionenviron

import (
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// MaxKeyLength is the length of an environment variable name at most.
const MaxKeyLength = 256

// ScopeType is the scope a system session environ applies to.
type ScopeType string

// The scope types. The database stores ScopePublic as global.
const (
	ScopePublic  ScopeType = "public"
	ScopeDomain  ScopeType = "domain"
	ScopeProject ScopeType = "project"
)

// Valid reports whether s is one of the scope types.
func (s ScopeType) Valid() bool {
	switch s {
	case ScopePublic, ScopeDomain, ScopeProject:
		return true
	}
	return false
}

// ValueSource is the system value a variable takes.
type ValueSource string

// The value sources. The first six win over the environ of a session, the last three lose to it.
const (
	SourceSessionID       ValueSource = "session_id"
	SourceSessionName     ValueSource = "session_name"
	SourceClusterSize     ValueSource = "cluster_size"
	SourceClusterReplicas ValueSource = "cluster_replicas"
	SourceClusterHosts    ValueSource = "cluster_hosts"
	SourcePreopenPorts    ValueSource = "preopen_ports"
	SourceUserUUID        ValueSource = "user_uuid"
	SourceUserEmail       ValueSource = "user_email"
	SourceUserName        ValueSource = "user_name"
)

// ValueSources returns the value sources, in the order the API lists them.
func ValueSources() []ValueSource {
	return []ValueSource{
		SourceSessionID, SourceSessionName, SourceClusterSize, SourceClusterReplicas, SourceClusterHosts,
		SourcePreopenPorts, SourceUserUUID, SourceUserEmail, SourceUserName,
	}
}

// Valid reports whether v is one of the value sources.
func (v ValueSource) Valid() bool { return slices.Contains(ValueSources(), v) }

// isName reports whether key is a letter or an underscore followed by letters, digits and underscores.
func isName(key string) bool {
	for i, c := range key {
		letter := c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return key != ""
}

// SystemSessionEnviron is a system session environ.
type SystemSessionEnviron struct {
	ID          entity.SystemSessionEnvironID
	Key         string
	ValueSource ValueSource
	ScopeType   ScopeType
	// ScopeID is the domain or the project; nil for a public environ.
	ScopeID   *uuid.UUID
	State     lifecycle.State
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt *time.Time
}

// Type is the entity type of a system session environ.
func Type() entity.Type { return entity.SystemSessionEnvironKind{}.Type() }

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func conflict(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg(msg)
}

// ValidateKey checks an environment variable name.
func ValidateKey(op errcode.Operation, key string) error {
	switch {
	case key == "" || len(key) > MaxKeyLength:
		return invalid(op, fmt.Sprintf("the key is 1 to %d characters", MaxKeyLength))
	case !isName(key):
		return invalid(op, "the key is an environment variable name: letters, digits and underscores, not starting with a digit")
	}
	return nil
}

// CreateInput is the input of a create. A public environ has ScopeType ScopePublic and no ScopeID.
type CreateInput struct {
	ScopeType   ScopeType
	ScopeID     uuid.UUID
	Key         string
	ValueSource ValueSource
}

// Validate checks the input. A scoped create names a domain or a project.
func (in CreateInput) Validate() error {
	if err := ValidateKey(errcode.Create, in.Key); err != nil {
		return err
	}
	if !in.ValueSource.Valid() {
		return invalid(errcode.Create, fmt.Sprintf("the value source %q is not one of the value sources", string(in.ValueSource)))
	}
	switch in.ScopeType {
	case ScopeDomain, ScopeProject:
		if in.ScopeID == uuid.Nil {
			return invalid(errcode.Create, "the scope id is needed")
		}
	case ScopePublic:
		return invalid(errcode.Create, "a public environ is made by the admin create")
	default:
		return invalid(errcode.Create, "the scope type is domain or project")
	}
	return nil
}

// PublicInput is the input of the admin create of a public environ.
type PublicInput struct {
	Key         string
	ValueSource ValueSource
}

// Validate checks the input.
func (in PublicInput) Validate() error {
	if err := ValidateKey(errcode.Create, in.Key); err != nil {
		return err
	}
	if !in.ValueSource.Valid() {
		return invalid(errcode.Create, fmt.Sprintf("the value source %q is not one of the value sources", string(in.ValueSource)))
	}
	return nil
}

// UpdateInput is the input of an update. Only the key changes.
type UpdateInput struct {
	Key *string
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool { return in.Key == nil }

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.Key == nil {
		return nil
	}
	return ValidateKey(errcode.Update, *in.Key)
}

// UpdateItem is one update of a list.
type UpdateItem struct {
	ID    entity.SystemSessionEnvironID
	Input UpdateInput
}

// ItemID returns the id of the item.
func (it UpdateItem) ItemID() entity.SystemSessionEnvironID { return it.ID }

// ItemInput returns the input of the item.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// DeletedUpdate is the conflict of an update of a deleted environ.
func DeletedUpdate() error {
	return conflict(errcode.Update, "a deleted system session environ cannot be updated")
}

// ScopeNotReady is the conflict of a create or a restore whose scope is not ready.
func ScopeNotReady(op errcode.Operation) error {
	return conflict(op, "the domain or the project of the environ is not ready")
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.SystemSessionEnvironID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no system session environ is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d system session environs are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.SystemSessionEnvironID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("system session environ %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters. A filter with no State condition anywhere reads the ready rows.
type Filter struct {
	EntityID    *query.UUIDFilter
	Key         *query.StringFilter
	ValueSource *query.StringFilter
	ScopeType   *query.EnumFilter[ScopeType]
	ScopeID     *query.UUIDFilter
	State       *query.EnumFilter[lifecycle.State]
	CreatedAt   *query.TimeFilter
	UpdatedAt   *query.TimeFilter
	DeletedAt   *query.TimeFilter
	Labels      *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// HasState reports whether the filter or a filter nested in it conditions on the state.
func (f Filter) HasState() bool {
	if f.State != nil {
		return true
	}
	for _, list := range [][]Filter{f.And, f.Or, f.Not} {
		for _, c := range list {
			if c.HasState() {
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
	OrderKey OrderField = iota
	OrderValueSource
	OrderCreatedAt
	OrderUpdatedAt
)

// SearchInput is the input of a search.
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
	KindDomain ScopeKind = iota
	KindProject
)

// Scope is a domain or a project the search is limited to.
type Scope struct {
	Kind ScopeKind
	ID   entity.RuntimeID
}

// Runtime returns the entity id of the scope.
func (s Scope) Runtime() entity.RuntimeID { return s.ID }

// DomainScope returns the scope of a domain.
func DomainScope(id entity.DomainID) Scope { return Scope{Kind: KindDomain, ID: id.Runtime()} }

// ProjectScope returns the scope of a project.
func ProjectScope(id entity.ProjectID) Scope { return Scope{Kind: KindProject, ID: id.Runtime()} }
