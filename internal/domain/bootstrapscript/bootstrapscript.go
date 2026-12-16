package bootstrapscript

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxScriptLength is the length of a script at most, in characters.
const MaxScriptLength = 65536

// Script is the bootstrap script of a user. Its content is the latest revision.
type Script struct {
	ID        entity.BootstrapScriptID
	UserID    entity.UserID
	IsDefault bool
	CreatedAt time.Time
	// LatestRevisionID is the revision with the highest number, the one a session uses.
	LatestRevisionID entity.BootstrapScriptRevisionID
}

// Revision is one content of a script.
type Revision struct {
	ID             entity.BootstrapScriptRevisionID
	ScriptID       entity.BootstrapScriptID
	RevisionNumber int32
	Script         string
	// CreatorID is nil after the user who wrote the revision is purged.
	CreatorID *entity.UserID
	CreatedAt time.Time
}

// Type is the field type of a bootstrap script.
func Type() entity.Type { return entity.BootstrapScriptKind{}.FieldType() }

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// DefaultPurge is the conflict of a purge of the default script.
func DefaultPurge() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).WithMsg("the default script cannot be purged: unset or switch the default first")
}

// Normalize turns CRLF and a lone CR into LF and trims the ends. The script is stored as
// Normalize returns it.
func Normalize(script string) string {
	script = strings.ReplaceAll(script, "\r\n", "\n")
	script = strings.ReplaceAll(script, "\r", "\n")
	return strings.TrimSpace(script)
}

// NormalizeScript normalizes the script and checks its length.
func NormalizeScript(op errcode.Operation, script string) (string, error) {
	out := Normalize(script)
	if utf8.RuneCountInString(out) > MaxScriptLength {
		return "", invalid(op, fmt.Sprintf("the script is at most %d characters", MaxScriptLength))
	}
	return out, nil
}

// CreateInput is the input of a create: the script of the user and its first revision.
type CreateInput struct {
	UserID entity.UserID
	Script string
}

// Validate checks the input and returns the script to store.
func (in CreateInput) Validate() (string, error) { return NormalizeScript(errcode.Create, in.Script) }

// RevisionInput is the input of the add of a revision.
type RevisionInput struct {
	Script string
}

// Validate checks the input and returns the script to store.
func (in RevisionInput) Validate() (string, error) { return NormalizeScript(errcode.Update, in.Script) }

// Filter is the filter of the script search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	FieldID   *query.UUIDFilter
	IsDefault *bool
	CreatedAt *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the script search sorts by.
type OrderField int

// The order fields.
const OrderCreatedAt OrderField = iota

// SearchInput is the input of a script search.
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

// RevisionFilter is the filter of the revision search.
type RevisionFilter struct {
	RevisionNumber *query.IntFilter
	CreatedAt      *query.TimeFilter
}

// RevisionOrderField is a field the revision search sorts by.
type RevisionOrderField int

// The revision order fields.
const (
	OrderRevisionNumber RevisionOrderField = iota
	OrderRevisionCreatedAt
)

// RevisionSearchInput is the input of a revision search.
type RevisionSearchInput struct {
	Filter RevisionFilter
	// Order is the list of order keys, the first key first. Nil is revision_number descending.
	Order []query.Order[RevisionOrderField]
	Page  query.Page
	Skip  query.Skip
}

// OffsetPage returns Page.
func (in RevisionSearchInput) OffsetPage() query.Page { return in.Page }
