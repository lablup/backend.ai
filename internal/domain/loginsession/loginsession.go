package loginsession

import (
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Limits of a request.
const (
	MaxBulkItems = 100
	MaxScopes    = 100
)

// Status is the state of a login session.
type Status string

// The statuses. A session leaves active once and stays in the table.
const (
	StatusActive      Status = "active"
	StatusInvalidated Status = "invalidated"
	StatusRevoked     Status = "revoked"
)

// LoginSession is a login session as the layers exchange it. The token hash is not part of it.
type LoginSession struct {
	ID                entity.LoginSessionID
	UserID            entity.UserID
	LoginClientTypeID *entity.LoginClientTypeID
	Status            Status
	LastAccessedAt    *time.Time
	InvalidatedAt     *time.Time
	CreatedAt         time.Time
}

// Type is the field type of a login session.
func Type() entity.Type { return entity.LoginSessionKind{}.FieldType() }

// Filter is the filter of the login session search. The conditions that are set apply together,
// and And, Or and Not nest filters.
type Filter struct {
	FieldID           *query.UUIDFilter
	UserID            *query.UUIDFilter
	LoginClientTypeID *query.UUIDFilter
	Status            *query.EnumFilter[Status]
	CreatedAt         *query.TimeFilter
	LastAccessedAt    *query.TimeFilter
	InvalidatedAt     *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the login session search sorts by.
type OrderField int

// The order fields of the login session search.
const OrderCreatedAt OrderField = iota

// SearchInput is the input of the login session search.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// ScopedSearchInput is the input of the search of the sessions of users: the sessions of every
// user in UserIDs.
type ScopedSearchInput struct {
	UserIDs []entity.UserID
	SearchInput
}

// Validate checks the scopes: at least one user, at most MaxScopes, each once.
func (in ScopedSearchInput) Validate() error {
	switch {
	case len(in.UserIDs) == 0:
		return invalid(errcode.Search, "no user is named")
	case len(in.UserIDs) > MaxScopes:
		return invalid(errcode.Search, fmt.Sprintf("%d users are named, over the limit %d", len(in.UserIDs), MaxScopes))
	}
	seen := make(map[entity.UserID]struct{}, len(in.UserIDs))
	for _, id := range in.UserIDs {
		if _, ok := seen[id]; ok {
			return invalid(errcode.Search, fmt.Sprintf("the user %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk revoke: at least one, at most MaxBulkItems,
// and each session once.
func ValidateBulkIDs(ids []entity.LoginSessionID) error {
	switch {
	case len(ids) == 0:
		return invalid(errcode.Update, "no session is named")
	case len(ids) > MaxBulkItems:
		return invalid(errcode.Update, fmt.Sprintf("%d sessions are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.LoginSessionID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(errcode.Update, fmt.Sprintf("the session %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func userOperation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: entity.UserKind{}.Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// ScopedSearchOperation is the read of the sessions of a user: a read of the user.
func ScopedSearchOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: userOperation(rbac.PermissionRead, "search_login_sessions", errcode.Search)}
}

// SearchOperation is the global read of the sessions of every user.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: rbac.Operation{
		EntityType: Type(), Permission: rbac.PermissionRead, ActionName: "search_login_sessions", CodeOperation: errcode.Search,
	}}
}

// RevokeOperation is the revoke of a session: an update of its user.
func RevokeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: userOperation(rbac.PermissionUpdate, "revoke_login_session", errcode.Update)}
}

// BulkRevokeOperation is the partial bulk revoke of sessions: an update of the user of each.
func BulkRevokeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: userOperation(rbac.PermissionUpdate, "bulk_revoke_login_sessions", errcode.Update)}
}

// RevokeUserOperation is the revoke of every session of a user: an update of the user.
func RevokeUserOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: userOperation(rbac.PermissionUpdate, "revoke_user_login_sessions", errcode.Update)}
}
