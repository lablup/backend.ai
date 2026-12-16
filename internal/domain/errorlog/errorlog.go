package errorlog

import (
	"encoding/json"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The limits of an error log.
const (
	MaxMessageChars   = 65536
	MaxTracebackChars = 65536
	MaxContextEnvSize = 8192
)

// Severity is the severity of an error log.
type Severity string

// The severities, as the database stores them.
const (
	SeverityCritical Severity = "critical"
	SeverityError    Severity = "error"
	SeverityWarning  Severity = "warning"
	SeverityInfo     Severity = "info"
	SeverityDebug    Severity = "debug"
)

// Valid reports whether s is one of the severities.
func (s Severity) Valid() bool {
	switch s {
	case SeverityCritical, SeverityError, SeverityWarning, SeverityInfo, SeverityDebug:
		return true
	}
	return false
}

// ErrorLog is an error log as the layers exchange it.
type ErrorLog struct {
	ID            entity.ErrorLogID
	UserID        *entity.UserID
	Severity      Severity
	Source        string
	Message       string
	ContextLang   string
	ContextEnv    []byte
	RequestURL    *string
	RequestStatus *int32
	Traceback     *string
	IsCleared     bool
	CreatedAt     time.Time
}

// Type is the field type of an error log.
func Type() entity.Type { return entity.ErrorLogKind{}.FieldType() }

// CreateInput is the input of an error log create. The owner is the acting user.
type CreateInput struct {
	Severity      Severity
	Source        string
	Message       string
	ContextLang   string
	ContextEnv    []byte
	RequestURL    *string
	RequestStatus *int32
	Traceback     *string
}

// Validate checks the input: a severity, a source and a language, a message of at most
// MaxMessageChars characters, a traceback of at most MaxTracebackChars characters and a
// context environment that is an object of at most MaxContextEnvSize bytes.
func (in CreateInput) Validate() error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), errcode.Create, errcode.InvalidInput).WithMsg(msg)
	}
	var env map[string]json.RawMessage
	switch {
	case !in.Severity.Valid():
		return invalid(fmt.Sprintf("severity %q is not one of critical, error, warning, info and debug", in.Severity))
	case in.Source == "":
		return invalid("source is empty")
	case in.ContextLang == "":
		return invalid("context language is empty")
	case in.Message == "" || utf8.RuneCountInString(in.Message) > MaxMessageChars:
		return invalid(fmt.Sprintf("message must have 1 to %d characters", MaxMessageChars))
	case in.Traceback != nil && utf8.RuneCountInString(*in.Traceback) > MaxTracebackChars:
		return invalid(fmt.Sprintf("traceback has over %d characters", MaxTracebackChars))
	case json.Unmarshal(in.ContextEnv, &env) != nil || env == nil:
		return invalid("context environment must be a JSON object")
	case len(in.ContextEnv) > MaxContextEnvSize:
		return invalid(fmt.Sprintf("context environment is over %d bytes", MaxContextEnvSize))
	}
	return nil
}

// MaxBulkItems is the most error logs a partial bulk update takes.
const MaxBulkItems = 100

// UpdateInput is the input of an error log update: the one field that changes.
type UpdateInput struct {
	IsCleared bool
}

// BulkUpdateItem is one error log of a partial bulk update with its input.
type BulkUpdateItem struct {
	ID    entity.ErrorLogID
	Input UpdateInput
}

// ValidateBulkUpdate checks the items of a partial bulk update: at least one, at most
// MaxBulkItems, and each log once.
func ValidateBulkUpdate(items []BulkUpdateItem) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), errcode.Update, errcode.InvalidInput).WithMsg(msg)
	}
	if len(items) == 0 {
		return invalid("no error log is named")
	}
	if len(items) > MaxBulkItems {
		return invalid(fmt.Sprintf("%d error logs are named, over the limit %d", len(items), MaxBulkItems))
	}
	seen := make(map[entity.ErrorLogID]struct{}, len(items))
	for _, it := range items {
		if _, ok := seen[it.ID]; ok {
			return invalid(fmt.Sprintf("the error log %s is named twice", it.ID))
		}
		seen[it.ID] = struct{}{}
	}
	return nil
}

// Filter is the filter of the error log search. The conditions that are set apply
// together, and And, Or and Not nest filters.
type Filter struct {
	FieldID       *query.UUIDFilter
	UserID        *query.UUIDFilter
	Severity      *query.EnumFilter[Severity]
	Source        *query.StringFilter
	IsCleared     *bool
	RequestStatus *query.IntFilter
	CreatedAt     *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the error log search sorts by.
type OrderField int

// The order fields of the error log search.
const (
	OrderCreatedAt OrderField = iota
)

// SearchInput is the input of the error log search.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// ScopedSearchInput is the input of the search of the error logs of one user.
type ScopedSearchInput struct {
	UserID entity.UserID
	SearchInput
}

func operation(t entity.Type, p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: t, Permission: p, ActionName: action, CodeOperation: code}
}

// CreateOperation is the create of an error log: an update of the owner user.
func CreateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(entity.UserKind{}.Type(), rbac.PermissionUpdate, "create_error_log", errcode.Create)}
}

// ScopedSearchOperation is the read of the error logs of a user: a read of the owner user.
func ScopedSearchOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(entity.UserKind{}.Type(), rbac.PermissionRead, "search_error_logs", errcode.Search)}
}

// BulkGetOperation is the partial bulk get of error logs by id: a read of the owner user of
// each log.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(entity.UserKind{}.Type(), rbac.PermissionRead, "bulk_get_error_logs", errcode.Read)}
}

// GetOperation is the get of an error log: a read of the owner user.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(entity.UserKind{}.Type(), rbac.PermissionRead, "get_error_log", errcode.Read)}
}

// UpdateOperation is the update of an error log: an update of the owner user.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(entity.UserKind{}.Type(), rbac.PermissionUpdate, "update_error_log", errcode.Update)}
}

// BulkUpdateOperation is the partial bulk update of error logs: an update of the owner user
// of each log.
func BulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(entity.UserKind{}.Type(), rbac.PermissionUpdate, "partial_bulk_update_error_logs", errcode.Update)}
}

// SearchOperation is the global read of the error logs.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(Type(), rbac.PermissionRead, "search_error_logs", errcode.Search)}
}
