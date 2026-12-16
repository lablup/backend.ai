package idlechecker

import (
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ScopeType is the kind of scope a checker is bound to. The value is the `scope_type` column
// and the entity type of the scope.
type ScopeType string

// The scope types.
const (
	ScopeDomain        ScopeType = "domain"
	ScopeProject       ScopeType = "project"
	ScopeResourceGroup ScopeType = "resource_group"
	ScopeUser          ScopeType = "user"
)

// ScopeTypes are the scope types a checker is bound to.
func ScopeTypes() []ScopeType {
	return []ScopeType{ScopeDomain, ScopeProject, ScopeResourceGroup, ScopeUser}
}

// EntityType is the entity type of the scope.
func (t ScopeType) EntityType() entity.Type { return entity.Type(t) }

// Binding is the relation of an idle checker and a scope. The row has no id of its own.
type Binding struct {
	IdleCheckerID entity.IdleCheckerID
	ScopeType     ScopeType
	ScopeID       uuid.UUID
	Enabled       bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Pair names one binding: a scope and a checker.
type Pair struct {
	ScopeType     ScopeType
	ScopeID       uuid.UUID
	IdleCheckerID entity.IdleCheckerID
}

// Ends are the two ends of the pair, the scope first.
func (p Pair) Ends() [2]entity.RuntimeID {
	return [2]entity.RuntimeID{p.Scope(), p.IdleCheckerID.Runtime()}
}

// Scope is the scope end of the pair.
func (p Pair) Scope() entity.RuntimeID {
	return entity.RuntimeID{Type: p.ScopeType.EntityType(), UUID: p.ScopeID}
}

// ValidatePairs checks the pairs of a partial bulk operation: at least one, at most
// MaxBulkItems, each pair once.
func ValidatePairs(op errcode.Operation, pairs []Pair) error {
	switch {
	case len(pairs) == 0:
		return invalid(op, "no pair is named")
	case len(pairs) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d pairs are named, over the limit %d", len(pairs), MaxBulkItems))
	}
	seen := make(map[Pair]struct{}, len(pairs))
	for _, p := range pairs {
		if _, ok := seen[p]; ok {
			return invalid(op, fmt.Sprintf("the pair of %s %s and idle checker %s is named twice", p.ScopeType, p.ScopeID, p.IdleCheckerID))
		}
		seen[p] = struct{}{}
	}
	return nil
}

// BindingFilter is the filter of the bindings under a scope. The conditions that are set apply
// together.
type BindingFilter struct {
	Enabled   *bool
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter
}

// BindingOrderField is a field the list of bindings sorts by.
type BindingOrderField int

// The order fields of the bindings.
const (
	BindingOrderCreatedAt BindingOrderField = iota
	BindingOrderUpdatedAt
)

// String returns the name of the order field as the API spells it.
func (f BindingOrderField) String() string {
	switch f {
	case BindingOrderCreatedAt:
		return "created_at"
	case BindingOrderUpdatedAt:
		return "updated_at"
	}
	return "unknown"
}

// ScopeListInput is the input of the list of the bindings under each of several scopes of one
// type: the filter, the order, the page and the skip apply to each scope on its own.
type ScopeListInput struct {
	ScopeType ScopeType
	Scopes    []uuid.UUID
	Filter    BindingFilter
	// Order is the list of order keys. Nil is the checker id.
	Order []query.Order[BindingOrderField]
	Page  query.Page
	Skip  query.Skip
}

// ScopeList is the bindings under one scope.
type ScopeList struct {
	ScopeID uuid.UUID
	Page    query.Result[Binding]
}
