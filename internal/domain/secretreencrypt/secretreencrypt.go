package secretreencrypt

import (
	"context"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// EntityType is the entity type of the operations. It has no node in the permission graph and
// no role holds a bit on it, so the global READ passes for a superadmin and a monitor only.
const EntityType entity.Type = "secret"

// ErrorDomain is the domain of the errors of this package.
const ErrorDomain errcode.ErrorDomain = "secret"

// StatusOperation is the read of the status. A superadmin and a monitor pass it.
func StatusOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: rbac.Operation{
		EntityType: EntityType, Permission: rbac.PermissionRead, ActionName: "read_secret_status", CodeOperation: errcode.Read,
	}}
}

// ReencryptOperation is one chunk of a pass. Only a superadmin passes it.
func ReencryptOperation() rbac.SuperadminOp {
	return rbac.SuperadminOp{Operation: rbac.Operation{
		EntityType: EntityType, Permission: rbac.PermissionUpdate, ActionName: "reencrypt_secrets", CodeOperation: errcode.Update,
	}}
}

// Column is a secret column, `<table>.<column>`: the associated data of its values.
type Column string

// ProviderPlain is the provider of a plaintext value, which has no key id.
const ProviderPlain = "plain"

// KeyCount is how many stored values of one column one key of one provider holds. A plaintext
// value is counted under ProviderPlain with no key id.
type KeyCount struct {
	Column   Column
	Provider string
	KeyID    string
	Count    int
}

// Status is the provider the write goes through and the stored values per column and key.
type Status struct {
	WriteProvider string
	Counts        []KeyCount
}

// Result is what one pass did and the status after it.
type Result struct {
	// Scanned is the number of rows the pass read.
	Scanned int
	// Reencrypted is the number of rows the pass wrote back. A row that changed after the pass
	// read it is not written and not counted.
	Reencrypted int
	Status      Status
}

// Secrets is what the API calls the store through.
type Secrets interface {
	// Status counts the stored secrets of every column per key (global READ).
	Status(ctx context.Context) (Status, error)
	// Reencrypt encrypts every stored secret again through the write provider and returns the
	// status after the pass (superadmin only).
	Reencrypt(ctx context.Context) (Result, error)
}

type tallyKey struct {
	column   Column
	provider string
	keyID    string
}

// Tally counts stored values per column, provider and key id.
type Tally struct {
	counts map[tallyKey]int
}

// NewTally returns an empty Tally.
func NewTally() *Tally { return &Tally{counts: make(map[tallyKey]int)} }

// Add counts one stored value of the column under its provider and key id. A plaintext value is
// counted under ProviderPlain with an empty key id.
func (t *Tally) Add(column Column, provider, keyID string) {
	t.counts[tallyKey{column: column, provider: provider, keyID: keyID}]++
}

// Counts returns the counts ordered by column, provider and key id.
func (t *Tally) Counts() []KeyCount {
	out := make([]KeyCount, 0, len(t.counts))
	for k, n := range t.counts {
		out = append(out, KeyCount{Column: k.column, Provider: k.provider, KeyID: k.keyID, Count: n})
	}
	slices.SortFunc(out, func(a, b KeyCount) int {
		return strings.Compare(a.sortKey(), b.sortKey())
	})
	return out
}

// sortKey orders by column, then provider, then key id.
func (c KeyCount) sortKey() string {
	return string(c.Column) + "\x00" + c.Provider + "\x00" + c.KeyID
}
