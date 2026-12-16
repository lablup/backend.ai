package sshkey

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Limits of a public key and of a request.
const (
	MaxPublicKeyLength = 16384
	MaxBulkItems       = 100
	MaxScopes          = 100
)

// SSHKey is an SSH public key as the layers exchange it. The private key is not part of it.
type SSHKey struct {
	ID        entity.SSHKeyID
	UserID    entity.UserID
	PublicKey string
	IsDefault bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Type is the field type of an SSH key.
func Type() entity.Type { return entity.SSHKeyKind{}.FieldType() }

// CreateInput is the input of a register: the public key of the user.
type CreateInput struct {
	UserID    entity.UserID
	PublicKey string
}

// Validate checks the input and returns the public key as it is stored: the OpenSSH line with
// no surrounding space.
func (in CreateInput) Validate() (string, error) {
	return ParsePublicKey(in.PublicKey)
}

// keyTypes are the key types of an OpenSSH public key line.
func keyTypes() map[string]struct{} {
	return map[string]struct{}{
		"ssh-ed25519": {}, "ssh-rsa": {}, "ecdsa-sha2-nistp256": {}, "ecdsa-sha2-nistp384": {},
		"ecdsa-sha2-nistp521": {}, "sk-ssh-ed25519@openssh.com": {}, "sk-ecdsa-sha2-nistp256@openssh.com": {},
	}
}

// ParsePublicKey checks that s is one line in the OpenSSH public key format, `<type> <base64>
// [comment]`: a known key type, a blob that decodes, starts with the same type and has a body of the form of that type with nothing after it. It returns
// the line with no surrounding space.
func ParsePublicKey(s string) (string, error) {
	line := strings.TrimSpace(s)
	switch {
	case line == "" || len(line) > MaxPublicKeyLength:
		return "", invalid(errcode.Create, fmt.Sprintf("a public key is 1 to %d bytes", MaxPublicKeyLength))
	case strings.ContainsAny(line, "\r\n"):
		return "", invalid(errcode.Create, "a public key is one line")
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return "", invalid(errcode.Create, "a public key is `<type> <base64> [comment]`")
	}
	if _, ok := keyTypes()[fields[0]]; !ok {
		return "", invalid(errcode.Create, fmt.Sprintf("%q is not a supported key type", fields[0]))
	}
	blob, err := base64.StdEncoding.DecodeString(fields[1])
	if err != nil {
		return "", invalid(errcode.Create, "the key is not base64")
	}
	const lenSize = 4
	if len(blob) < lenSize {
		return "", invalid(errcode.Create, "the key is too short")
	}
	n := int(binary.BigEndian.Uint32(blob))
	if n != len(fields[0]) || len(blob) < lenSize+n || string(blob[lenSize:lenSize+n]) != fields[0] {
		return "", invalid(errcode.Create, "the key type of the blob is not the type of the line")
	}
	if err := checkBody(fields[0], blob[lenSize+n:]); err != nil {
		return "", invalid(errcode.Create, fmt.Sprintf("the %s key body is malformed", fields[0]))
	}
	return line, nil
}

// ValidateBulkIDs checks the ids of a partial bulk purge: at least one, at most MaxBulkItems,
// and each key once.
func ValidateBulkIDs(ids []entity.SSHKeyID) error {
	switch {
	case len(ids) == 0:
		return invalid(errcode.Purge, "no key is named")
	case len(ids) > MaxBulkItems:
		return invalid(errcode.Purge, fmt.Sprintf("%d keys are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.SSHKeyID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(errcode.Purge, fmt.Sprintf("the key %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// Filter is the filter of the SSH key search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	FieldID   *query.UUIDFilter
	UserID    *query.UUIDFilter
	IsDefault *bool
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the SSH key search sorts by.
type OrderField int

// The order fields of the SSH key search.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
)

// SearchInput is the input of the SSH key search.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// ScopedSearchInput is the input of the search of the keys of users: the keys of every user in
// UserIDs. A user once is enough.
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

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: entity.UserKind{}.Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// CreateOperation is the register of a key: an update of the user.
func CreateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "create_ssh_key", errcode.Create)}
}

// GetOperation is the read of a key: a read of its user.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_ssh_key", errcode.Read)}
}

// BulkGetOperation is the partial bulk get of keys by id: a read of the user of each key.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_ssh_keys", errcode.Read)}
}

// ScopedSearchOperation is the read of the keys of a user: a read of the user.
func ScopedSearchOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "search_ssh_keys", errcode.Search)}
}

// SearchOperation is the global read of the keys of every user. Only the field requirement of
// the scoped search names it, as the fallback of a caller that may read every user.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: rbac.Operation{
		EntityType: Type(), Permission: rbac.PermissionRead, ActionName: "search_ssh_keys", CodeOperation: errcode.Search,
	}}
}

// UpdateOperation is the default switch of a key: an update of its user.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_ssh_key", errcode.Update)}
}

// PurgeOperation is the delete of a key: an update of its user.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "purge_ssh_key", errcode.Purge)}
}

// BulkPurgeOperation is the partial bulk delete of keys: an update of the user of each key.
func BulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "bulk_purge_ssh_keys", errcode.Purge)}
}

// UserNotReady is the conflict of a write on the keys of a user that is not ready.
func UserNotReady(op errcode.Operation) error {
	return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("the user is not ready")
}
