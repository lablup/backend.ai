package ingressfrontend

// The access tokens of a frontend (BEP-1092). A token is a field of the frontend and takes the
// permission of its target. Its text is `<row id>.<secret>` and the database holds the SHA-256
// of the text of the secret part only.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

const (
	// DefaultTokenLifetime is the lifetime of a token whose issue names no expiry.
	DefaultTokenLifetime = 90 * 24 * time.Hour
	// MaxTokenLifetime is the longest lifetime an issue may name.
	MaxTokenLifetime = 365 * 24 * time.Hour

	tokenSecretBytes = 32
	redacted         = "[redacted]"
)

// TokenText is the text of an access token. It never prints its value; convert it with string
// to answer it.
type TokenText string

// String implements fmt.Stringer.
func (TokenText) String() string { return redacted }

// GoString implements fmt.GoStringer.
func (TokenText) GoString() string { return redacted }

// LogValue implements slog.LogValuer.
func (TokenText) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalText implements encoding.TextMarshaler, so that an encoded value has no token.
func (TokenText) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// NewToken is the text of the token of the row id and the secret.
func NewToken(id ingressfrontend.AccessTokenID, secret TokenSecret) TokenText {
	return TokenText(id.String() + "." + string(secret.Text))
}

// TokenSecret is the secret part of a token and its hash.
type TokenSecret struct {
	// Text is exported so that fmt calls its methods: it prints an unexported field as it is.
	Text TokenText
	// Hash is the SHA-256 of the text of the secret.
	Hash TokenHash
}

// TokenHash is the hash of the secret of a token. It never prints its value.
type TokenHash []byte

// String implements fmt.Stringer.
func (TokenHash) String() string { return redacted }

// GoString implements fmt.GoStringer.
func (TokenHash) GoString() string { return redacted }

// LogValue implements slog.LogValuer.
func (TokenHash) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalText implements encoding.TextMarshaler, so that an encoded value has no hash.
func (TokenHash) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// NewTokenSecret returns a random secret of 256 bits.
func NewTokenSecret() (TokenSecret, error) {
	b := make([]byte, tokenSecretBytes)
	if _, err := rand.Read(b); err != nil {
		return TokenSecret{}, fmt.Errorf("read a token secret: %w", err)
	}
	text := base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(text))
	return TokenSecret{Text: TokenText(text), Hash: sum[:]}, nil
}

// TokenLifetime is the limits of the expiry of a token.
type TokenLifetime struct {
	Default time.Duration
	Max     time.Duration
}

// Expiry is the expiry of a token issued at now: requested, or now plus Default when it is nil.
// A time that is not after now, or after now plus Max, is invalid input.
func (l TokenLifetime) Expiry(now time.Time, requested *time.Time) (time.Time, error) {
	if requested == nil {
		return now.Add(l.Default), nil
	}
	invalid := errcode.NewEntity(TokenType(), errcode.Create, errcode.InvalidInput)
	switch {
	case !requested.After(now):
		return time.Time{}, invalid.WithMsg("expiresAt is not in the future")
	case requested.After(now.Add(l.Max)):
		return time.Time{}, invalid.WithMsg(fmt.Sprintf("expiresAt is more than %d days from now", int(l.Max.Hours())/24))
	}
	return *requested, nil
}

// AccessToken is an access token of a frontend. It holds neither the text nor the hash.
type AccessToken struct {
	ID         ingressfrontend.AccessTokenID
	FrontendID ingressfrontend.FrontendID
	// ExpiresAt is nil for a token of a deployment group only.
	ExpiresAt *time.Time
	// UserID is the user of a personal token. A token issued with the UPDATE of the target, and
	// one moved from an earlier version, has neither UserID nor DeploymentGroupID.
	UserID            *entity.UserID
	DeploymentGroupID *deploymentgroup.DeploymentGroupID
	CreatedAt         time.Time
}

// IssuedToken is the token an issue made and its text, which no read answers.
type IssuedToken struct {
	AccessToken AccessToken
	Token       TokenText
}

// IssueTokenInput is the input of the issue of a token.
type IssueTokenInput struct {
	FrontendID ingressfrontend.FrontendID
	// ExpiresAt is the expiry. Nil is the default lifetime.
	ExpiresAt *time.Time
}

// TokenFilter is the filter of a token search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type TokenFilter struct {
	ID        *query.UUIDFilter
	ExpiresAt *query.TimeFilter
	CreatedAt *query.TimeFilter

	And []TokenFilter
	Or  []TokenFilter
	Not []TokenFilter
}

// TokenOrderField is a field a token search sorts by.
type TokenOrderField int

// The order fields.
const (
	TokenOrderCreatedAt TokenOrderField = iota
	TokenOrderExpiresAt
)

// TokenSearchInput is the input of a token search.
type TokenSearchInput struct {
	Filter TokenFilter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[TokenOrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// TokenType is the type of a token in operations and errors.
func TokenType() entity.Type { return ingressfrontend.AccessTokenKind{}.FieldType() }

// IssueTokenOperation is the issue of a token: the UPDATE of the target.
func IssueTokenOperation() rbac.SingleOp {
	return tokenOperation(rbac.PermissionUpdate, "create_ingress_access_token", errcode.Create)
}

// IssuePersonalTokenOperation is the issue of a personal token: the USE of the target.
func IssuePersonalTokenOperation() rbac.SingleOp {
	return tokenOperation(rbac.PermissionUse, "create_my_ingress_access_token", errcode.Create)
}

// GetOwnTokenOperation is the get of a personal token by its user: the READ of the user itself.
func GetOwnTokenOperation() rbac.SingleOp {
	op := GetTokenOperation()
	op.Permission, op.SelfOnly = rbac.PermissionRead, true
	return op
}

// PurgeOwnTokenOperation is the purge of a personal token by its user: the UPDATE of the user
// itself.
func PurgeOwnTokenOperation() rbac.SingleOp {
	op := PurgeTokenOperation()
	op.Permission, op.SelfOnly = rbac.PermissionUpdate, true
	return op
}

// GetTokenOperation is the get of one token: the READ of the target.
func GetTokenOperation() rbac.SingleOp {
	return tokenOperation(rbac.PermissionRead, "get_ingress_access_token", errcode.Read)
}

// SearchTokensOperation is the search of the tokens of one frontend: the READ of the target.
func SearchTokensOperation() rbac.SingleOp {
	return tokenOperation(rbac.PermissionRead, "search_ingress_access_tokens", errcode.Search)
}

// SearchOwnTokensOperation is the search of the personal tokens of the acting user: the READ of
// the user itself.
func SearchOwnTokensOperation() rbac.SingleOp {
	op := tokenOperation(rbac.PermissionRead, "search_my_ingress_access_tokens", errcode.Search)
	op.SelfOnly = true
	return op
}

// PurgeTokenOperation is the purge of a token: the HARD_DELETE of the target.
func PurgeTokenOperation() rbac.SingleOp {
	return tokenOperation(rbac.PermissionHardDelete, "purge_ingress_access_token", errcode.Purge)
}

// tokenOperation names the field type: the type of the target is not known before the row is
// read, and the gate decides on the target whatever its type is.
func tokenOperation(p rbac.Permission, action string, code errcode.Operation) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{EntityType: TokenType(), Permission: p, ActionName: action, CodeOperation: code}}
}
