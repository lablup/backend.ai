package kernel

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Type is the entity type of a kernel.
func Type() entity.Type { return entity.KernelKind{}.FieldType() }

// Filter is the filter of the kernel search. The conditions that are set apply together. State
// and Result hold the stored values (lower case).
type Filter struct {
	ID            *query.UUIDFilter
	SessionID     *query.UUIDFilter
	KernelGroupID *query.UUIDFilter
	AgentID       *query.UUIDFilter
	State         *query.EnumFilter[string]
	Result        *query.EnumFilter[string]
	CreatedAt     *query.TimeFilter
	StartedAt     *query.TimeFilter
	TerminatedAt  *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// HasState reports whether the filter, or one of its nested filters, has a condition on the
// state, including one under Not. The search reads the current kernels only, and a filter with a
// condition on the state reads the kernels of earlier runs too, so the state names what it wants.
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

// OrderField is a field the kernel search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderTerminatedAt
	OrderStateChangedAt
	OrderClusterIdx
)

// SearchInput is the input of a kernel search. A search with no condition on the state returns
// the current kernels only.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// SearchOperation is the search of every kernel: the global READ of the sessions.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation("search_kernels", errcode.Search)}
}

// SearchOfAgentOperation is the search of the kernels of an agent: the READ of the sessions in
// the scope of the agent.
func SearchOfAgentOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation("search_kernels_of_agent", errcode.Search)}
}

func operation(action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: entity.SessionKind{}.Type(), Permission: rbac.PermissionRead, ActionName: action, CodeOperation: code}
}
