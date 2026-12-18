package usertoken

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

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

// Kind is the kind of a token, the second part of the token text.
type Kind string

// The kinds. A personal token is for an SDK, an automation and a local MCP server; a CLI token is
// for the CLI after the browser login.
const (
	KindPersonal Kind = "personal"
	KindCLI      Kind = "cli"
)

// ParseKind returns the kind a text names. The bool is false for another text.
func ParseKind(s string) (Kind, bool) {
	switch k := Kind(s); k {
	case KindPersonal, KindCLI:
		return k, true
	}
	return "", false
}

// Token is a token as the layers exchange it. The plain token and the hash are not part of it.
type Token struct {
	ID         entity.UserTokenID
	UserID     entity.UserID
	Kind       Kind
	Name       string
	ExpiresAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
	CreatedAt  time.Time
}

// Type is the field type of a token.
func Type() entity.Type { return entity.UserTokenKind{}.FieldType() }

// Issued is the result of the issue of a token: the token and its plain text, which is not stored
// and cannot be read again.
type Issued struct {
	Token Token
	Plain string
}

// Credential is what a request needs of a token row and of its user to authenticate.
type Credential struct {
	ID         entity.UserTokenID
	UserID     entity.UserID
	Kind       Kind
	Hash       []byte
	ExpiresAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
	// Role and DomainID are those of the user. Active is true when the user is active and not
	// deleted.
	Role     rbac.SystemRole
	DomainID entity.DomainID
	Active   bool
}

// ErrRejected is the error of a token that does not authenticate: another kind, a wrong secret,
// a revoked or an expired token, or a user that is not active.
var ErrRejected = errors.New("token rejected")

// Check decides whether the token text p, read at now, authenticates as c.
func (c Credential) Check(p Parsed, now time.Time) error {
	hashOK := subtle.ConstantTimeCompare(Hash(p.Secret), c.Hash) == 1
	switch {
	case !hashOK, p.Kind != c.Kind, c.RevokedAt != nil, !now.Before(c.ExpiresAt), !c.Active:
		return ErrRejected
	}
	return nil
}

// NeedsTouch reports whether the last use of the token is to be recorded at now: it is never
// recorded, or LastUsedInterval has passed.
func (c Credential) NeedsTouch(now time.Time) bool {
	return c.LastUsedAt == nil || now.Sub(*c.LastUsedAt) >= LastUsedInterval
}

// IssueInput is the input of the issue of a token to the user with Email.
type IssueInput struct {
	Email    string
	Name     string
	Kind     Kind
	Lifetime time.Duration
}

// Validate checks the name and the lifetime. A personal token lives DefaultLifetime when
// Lifetime is zero, and at most MaxLifetime.
func (in IssueInput) Validate() error {
	n := utf8.RuneCountInString(in.Name)
	switch {
	case in.Email == "":
		return invalid(errcode.Create, "the user is not named")
	case n < 1 || n > MaxNameLength:
		return invalid(errcode.Create, fmt.Sprintf("the name has %d characters, not between 1 and %d", n, MaxNameLength))
	case in.Kind != KindPersonal:
		return invalid(errcode.Create, "only a personal token is issued")
	case in.Lifetime <= 0:
		return invalid(errcode.Create, "the lifetime must be positive")
	case in.Lifetime > MaxLifetime:
		return invalid(errcode.Create, fmt.Sprintf("the lifetime %s is over the limit %s", in.Lifetime, MaxLifetime))
	}
	return nil
}

// Filter is the filter of the token search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	FieldID    *query.UUIDFilter
	UserID     *query.UUIDFilter
	Kind       *query.EnumFilter[Kind]
	Name       *query.StringFilter
	CreatedAt  *query.TimeFilter
	ExpiresAt  *query.TimeFilter
	LastUsedAt *query.TimeFilter
	RevokedAt  *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the token search sorts by.
type OrderField int

// The order fields of the token search.
const OrderCreatedAt OrderField = iota

// SearchInput is the input of the token search.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// ScopedSearchInput is the input of the search of the tokens of users.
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

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func userOperation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: entity.UserKind{}.Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// ScopedSearchOperation is the read of the tokens of a user: a read of the user.
func ScopedSearchOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: userOperation(rbac.PermissionRead, "search_user_tokens", errcode.Search)}
}

// SearchOperation is the global read of the tokens of every user.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: rbac.Operation{
		EntityType: Type(), Permission: rbac.PermissionRead, ActionName: "search_user_tokens", CodeOperation: errcode.Search,
	}}
}

// RevokeOperation is the revoke of a token: an update of its user.
func RevokeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: userOperation(rbac.PermissionUpdate, "revoke_user_token", errcode.Update)}
}
