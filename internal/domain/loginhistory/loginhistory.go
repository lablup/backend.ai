package loginhistory

import (
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// MaxScopes is the most users a scoped search names.
const MaxScopes = 100

// Result is the outcome a history row records.
type Result string

// The results of a history row.
const (
	ResultSuccess                    Result = "success"
	ResultFailedInvalidCredentials   Result = "failed_invalid_credentials"
	ResultFailedUserInactive         Result = "failed_user_inactive"
	ResultFailedBlocked              Result = "failed_blocked"
	ResultFailedPasswordExpired      Result = "failed_password_expired"
	ResultFailedRejectedByPolicy     Result = "failed_rejected_by_policy"
	ResultFailedRejectedByConflict   Result = "failed_rejected_by_conflict"
	ResultFailedSessionAlreadyExists Result = "failed_session_already_exists"
	ResultLogout                     Result = "logout"
	ResultRevokedByAdmin             Result = "revoked_by_admin"
	ResultRevokedByUser              Result = "revoked_by_user"
	ResultEvicted                    Result = "evicted"
	ResultExpired                    Result = "expired"
)

// LoginHistory is a row of login_history as the layers exchange it. ClientIP is the address
// with the masking policy of the history applied; nil when there is none or the policy drops it.
type LoginHistory struct {
	ID         entity.LoginHistoryID
	UserID     entity.UserID
	DomainID   *entity.DomainID
	Result     Result
	FailReason *string
	ClientIP   *string
	CreatedAt  time.Time
}

// Type is the field type of a login history row.
func Type() entity.Type { return entity.LoginHistoryKind{}.FieldType() }

// Filter is the filter of the login history searches. The conditions that are set apply
// together, and And, Or and Not nest filters.
type Filter struct {
	FieldID   *query.UUIDFilter
	UserID    *query.UUIDFilter
	DomainID  *query.UUIDFilter
	Result    *query.EnumFilter[Result]
	CreatedAt *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the offset search sorts by.
type OrderField int

// The order fields of the offset search.
const OrderCreatedAt OrderField = iota

// SearchInput is the input of the offset searches.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// ScopedSearchInput is the input of the search of the history of users.
type ScopedSearchInput struct {
	UserIDs []entity.UserID
	SearchInput
}

// Validate checks the scopes: at least one user, at most MaxScopes, each once.
func (in ScopedSearchInput) Validate() error {
	switch {
	case len(in.UserIDs) == 0:
		return invalid("no user is named")
	case len(in.UserIDs) > MaxScopes:
		return invalid(fmt.Sprintf("%d users are named, over the limit %d", len(in.UserIDs), MaxScopes))
	}
	seen := make(map[entity.UserID]struct{}, len(in.UserIDs))
	for _, id := range in.UserIDs {
		if _, ok := seen[id]; ok {
			return invalid(fmt.Sprintf("the user %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// CursorSearchInput is the input of the cursor search. The order is fixed: the creation time,
// then the id, newest first.
type CursorSearchInput struct {
	Filter Filter
	// After is the cursor of the last row of the previous page; nil starts from the newest.
	After *string
	// Limit is the page size; nil is query.DefaultLimit.
	Limit *int
	Skip  query.Skip
}

// CursorAfter returns After.
func (in CursorSearchInput) CursorAfter() *string { return in.After }

// Item is a row with the cursor of its position in the order of the search.
type Item struct {
	History LoginHistory
	Cursor  string
}

// CursorPage is one page of a cursor search. There is no total count.
type CursorPage struct {
	Items   []Item
	HasNext bool
}

func invalid(msg string) error {
	return errcode.NewEntity(Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// GroupField is a field the aggregate groups by. CreatedAt is a time group and takes an
// interval and a time zone.
type GroupField int

// The group fields.
const (
	GroupResult GroupField = iota
	GroupDomainID
	GroupUserID
	GroupCreatedAt
)

// IsTime reports whether the group field is cut into time buckets.
func (f GroupField) IsTime() bool { return f == GroupCreatedAt }

// AggregatePart is the part of a group an aggregate orders by: the key of a group field (which
// the aggregate must group by), or the number of rows of a group.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartResult AggregatePart = iota
	PartDomainID
	PartUserID
	PartCreatedAt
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

func operation(action string) rbac.Operation {
	return rbac.Operation{EntityType: entity.UserKind{}.Type(), Permission: rbac.PermissionRead, ActionName: action, CodeOperation: errcode.Search}
}

// ScopedSearchOperation is the read of the history of a user: a read of the user.
func ScopedSearchOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation("search_login_history")}
}

// SearchOperation is the global read of the history of every user.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: rbac.Operation{
		EntityType: Type(), Permission: rbac.PermissionRead, ActionName: "search_login_history", CodeOperation: errcode.Search,
	}}
}

// AggregateOperation is the global aggregate. Its gate is that of the search.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: rbac.Operation{
		EntityType: Type(), Permission: rbac.PermissionRead, ActionName: "aggregate_login_history", CodeOperation: errcode.Search,
	}}
}
