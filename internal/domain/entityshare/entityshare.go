package entityshare

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// MaxScopes is the most values one list of a scoped search names.
const MaxScopes = 100

// MaxEmailLength is the longest recipient email address.
const MaxEmailLength = 64

// Status is the business state of a share.
type Status string

// The statuses of a share.
const (
	StatusPending  Status = "pending"
	StatusAccepted Status = "accepted"
	StatusRejected Status = "rejected"
	StatusCanceled Status = "canceled"
	StatusRevoked  Status = "revoked"
)

// IngressTargetName is the target name of a share of an ingress: the name of its session or
// deployment, then the app, or the port when there is no app. With neither, which is the first
// port of a deployment, it is the name alone.
func IngressTargetName(target string, app *string, port *int32) string {
	switch {
	case app != nil:
		return target + ":" + *app
	case port != nil:
		return target + ":" + strconv.Itoa(int(*port))
	}
	return target
}

// Type is the entity type of a share.
func Type() entity.Type { return entity.EntityShareKind{}.Type() }

// EntityShare is a row of entity_shares as the layers exchange it.
type EntityShare struct {
	ID entity.EntityShareID
	// Target is the shared entity.
	Target entity.RuntimeID
	// TargetName is the name of the target, set by the store. nil when the target is deleted or
	// its type has no name. That of an ingress is IngressTargetName, nil once its deletion is
	// wanted.
	TargetName *string
	// SharerUserID is nil after the sharer is purged.
	SharerUserID *entity.UserID
	// Recipient is the user or the project the share is addressed to; nil for an address
	// with no account.
	Recipient      *entity.RuntimeID
	RecipientEmail *string
	// Cap is the mask of the operations the share allows; nil is every operation.
	Cap       *rbac.Permission
	Status    Status
	ExpiresAt *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Expired reports whether the share is a pending offer whose time has passed at now. The row
// is not changed.
func (s EntityShare) Expired(now time.Time) bool {
	return s.Status == StatusPending && s.ExpiresAt != nil && !s.ExpiresAt.After(now)
}

// Permissions lists the operations the share allows; an empty list is every operation. A stored
// bit that is no operation is listed as it is, so that a share is not read as allowing other ones.
func (s EntityShare) Permissions() []rbac.Permission {
	if s.Cap == nil {
		return nil
	}
	out := Bits(*s.Cap)
	if rest := *s.Cap &^ rbac.PermissionFull(); rest != 0 {
		out = append(out, rest)
	}
	return out
}

type bitName struct {
	bit  rbac.Permission
	name string
}

func bitNames() []bitName {
	return []bitName{
		{rbac.PermissionRead, "read"},
		{rbac.PermissionUpdate, "update"},
		{rbac.PermissionCreate, "create"},
		{rbac.PermissionSoftDelete, "soft_delete"},
		{rbac.PermissionHardDelete, "hard_delete"},
	}
}

// Bits splits a mask into its bits, in the order read, update, create, soft delete, hard delete.
func Bits(mask rbac.Permission) []rbac.Permission {
	var out []rbac.Permission
	for _, b := range bitNames() {
		if mask.Covers(b.bit) {
			out = append(out, b.bit)
		}
	}
	return out
}

// CapOf joins the names of the permission bits, in either case, into a mask. No name is nil,
// which is every operation. A name that is not a bit is invalid input.
func CapOf(names []string) (*rbac.Permission, error) {
	if len(names) == 0 {
		return nil, nil
	}
	var mask rbac.Permission
	for _, n := range names {
		found := false
		for _, b := range bitNames() {
			if b.name == strings.ToLower(n) {
				mask |= b.bit
				found = true
			}
		}
		if !found {
			return nil, invalid(errcode.Create, fmt.Sprintf("%q is not a permission", n))
		}
	}
	return &mask, nil
}

// Recipient is who a share is offered to: exactly one field is set.
type Recipient struct {
	User    *entity.UserID
	Project *entity.ProjectID
	Email   *string
}

// CreateInput is the input of the offer of a share.
type CreateInput struct {
	Target    entity.RuntimeID
	Recipient Recipient
	// Cap is the mask of the operations offered; nil is every operation.
	Cap       *rbac.Permission
	ExpiresAt *time.Time
}

// Validate checks that the target is named and the recipient is one of the three forms.
func (in CreateInput) Validate() error {
	if in.Target.Type == "" || in.Target.UUID == uuid.Nil {
		return invalid(errcode.Create, "the target is not named")
	}
	set := 0
	if in.Recipient.User != nil {
		set++
	}
	if in.Recipient.Project != nil {
		set++
	}
	if in.Recipient.Email != nil {
		set++
		if n := len(*in.Recipient.Email); n == 0 || n > MaxEmailLength {
			return invalid(errcode.Create, fmt.Sprintf("the email address has %d characters, not 1 to %d", n, MaxEmailLength))
		}
	}
	if set != 1 {
		return invalid(errcode.Create, "the recipient is one of a user, a project and an email address")
	}
	return nil
}

// Filter is the filter of the share searches. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	EntityID       *query.UUIDFilter
	TargetType     *query.StringFilter
	TargetID       *query.UUIDFilter
	SharerUserID   *query.UUIDFilter
	RecipientType  *query.StringFilter
	RecipientID    *query.UUIDFilter
	RecipientEmail *query.StringFilter
	Status         *query.EnumFilter[Status]
	ExpiresAt      *query.TimeFilter
	CreatedAt      *query.TimeFilter
	UpdatedAt      *query.TimeFilter
	Labels         *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the searches sort by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
)

// SearchInput is the input of the searches.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// Scope names what a scoped search reads. The conditions of every list are ORed.
type Scope struct {
	RecipientUsers    []entity.UserID
	RecipientProjects []entity.ProjectID
	Sharers           []entity.UserID
	Targets           []entity.RuntimeID
}

// Runtimes lists the entities the gate decides the READ on: every user, project and target.
func (s Scope) Runtimes() []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(s.RecipientUsers)+len(s.RecipientProjects)+len(s.Sharers)+len(s.Targets))
	for _, id := range s.RecipientUsers {
		out = append(out, id.Runtime())
	}
	for _, id := range s.RecipientProjects {
		out = append(out, id.Runtime())
	}
	for _, id := range s.Sharers {
		out = append(out, id.Runtime())
	}
	return append(out, s.Targets...)
}

// Validate checks the scope: at least one condition, at most MaxScopes in a list, each once.
func (s Scope) Validate() error {
	if len(s.RecipientUsers)+len(s.RecipientProjects)+len(s.Sharers)+len(s.Targets) == 0 {
		return invalid(errcode.Search, "no scope is named")
	}
	if err := checkList("recipient users", s.RecipientUsers); err != nil {
		return err
	}
	if err := checkList("recipient projects", s.RecipientProjects); err != nil {
		return err
	}
	if err := checkList("sharers", s.Sharers); err != nil {
		return err
	}
	return checkList("targets", s.Targets)
}

func checkList[T comparable](name string, list []T) error {
	if len(list) > MaxScopes {
		return invalid(errcode.Search, fmt.Sprintf("%d %s are named, over the limit %d", len(list), name, MaxScopes))
	}
	seen := make(map[T]struct{}, len(list))
	for _, v := range list {
		if _, ok := seen[v]; ok {
			return invalid(errcode.Search, fmt.Sprintf("%s: %v is named twice", name, v))
		}
		seen[v] = struct{}{}
	}
	return nil
}

// ScopedSearchInput is the input of the search of the shares of a scope.
type ScopedSearchInput struct {
	Scope Scope
	SearchInput
}

// Side is the side of a share the acting user is on.
type Side string

// The sides.
const (
	SideRecipient Side = "recipient"
	SideSharer    Side = "sharer"
)

// MySearchInput is the input of the search of the shares the acting user offered or received.
type MySearchInput struct {
	// Sides is the sides to read; empty is both.
	Sides []Side
	SearchInput
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func scopeOperation(p rbac.Permission, action string, code errcode.Operation) rbac.ScopeOp {
	return rbac.ScopeOp{Operation: rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}}
}

func singleOperation(p rbac.Permission, action string, code errcode.Operation) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}}
}

// CreateOperation is the offer of a share: a CREATE of shares in the scope of the target.
func CreateOperation() rbac.ScopeOp {
	return scopeOperation(rbac.PermissionCreate, "create_entity_share", errcode.Create)
}

// GetOperation is the read of a share.
func GetOperation() rbac.SingleOp {
	return singleOperation(rbac.PermissionRead, "get_entity_share", errcode.Read)
}

// ScopedSearchOperation is the read of the shares of the scopes.
func ScopedSearchOperation() rbac.ScopeOp {
	return scopeOperation(rbac.PermissionRead, "scoped_search_entity_shares", errcode.Search)
}

// MySearchOperation is the read of the user the shares are searched of: the acting user.
func MySearchOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.UserKind{}.Type(), Permission: rbac.PermissionRead, ActionName: "my_search_entity_shares", CodeOperation: errcode.Search,
	}}
}

// RespondOperation is the accept, the reject and the leave of a share: an UPDATE of shares in
// the scope of the recipient.
func RespondOperation(action string) rbac.ScopeOp {
	return scopeOperation(rbac.PermissionUpdate, action, errcode.Update)
}

// WithdrawOperation is the cancel and the revoke of a share: a SOFT_DELETE of the share.
func WithdrawOperation(action string) rbac.SingleOp {
	return singleOperation(rbac.PermissionSoftDelete, action, errcode.SoftDelete)
}
