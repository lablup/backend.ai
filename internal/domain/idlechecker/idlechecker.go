// Package idlechecker holds the idle checker, its bindings to the scopes and the check result
// of a session as the layers exchange them, and their rules: the input checks, the entity
// extension of each kind, the operations the gate decides and the search filter.
package idlechecker

import (
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// The limits of the columns of `idle_checkers`, and of a partial bulk operation.
const (
	MaxNameLength = 128
	MaxTypeLength = 64
	MaxBulkItems  = 100
)

// The session types a checker evaluates, as `target_session_types` stores them.
const (
	SessionInteractive = "interactive"
	SessionBatch       = "batch"
	SessionInference   = "inference"
	SessionSystem      = "system"
)

// SessionTypes are the session types a checker may name.
func SessionTypes() []string {
	return []string{SessionInteractive, SessionBatch, SessionInference, SessionSystem}
}

// IdleChecker is an idle checker as the layers exchange it.
type IdleChecker struct {
	ID          entity.IdleCheckerID
	Name        string
	Description *string
	// Type is the name of the entity extension of the checker.
	Type     string
	Settings entityext.Settings
	// MetricPresetID is set for a utilization checker only.
	MetricPresetID            *entity.MetricPresetID
	TargetSessionTypes        []string
	InitialGracePeriodSeconds int32
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
}

// Type is the entity type of an idle checker.
func Type() entity.Type { return entity.IdleCheckerKind{}.Type() }

// CreateInput is the input of a create. Settings is the JSON the client sent.
type CreateInput struct {
	Name                      string
	Description               *string
	Type                      string
	Settings                  []byte
	MetricPresetID            *entity.MetricPresetID
	TargetSessionTypes        []string
	InitialGracePeriodSeconds int
}

// Validate checks the input except the settings, which the entity extension of the type checks
// (Kinds).
func (in CreateInput) Validate() error {
	if err := checkName(errcode.Create, in.Name); err != nil {
		return err
	}
	if err := checkType(errcode.Create, in.Type); err != nil {
		return err
	}
	if err := checkSessionTypes(errcode.Create, in.TargetSessionTypes); err != nil {
		return err
	}
	if err := checkGrace(errcode.Create, in.InitialGracePeriodSeconds); err != nil {
		return err
	}
	return checkPresetFor(errcode.Create, in.Type, in.MetricPresetID != nil)
}

// UpdateInput is the input of an update. A field left out stays; a description and a metric
// preset sent as null are cleared. A new type needs its settings, and a settings change keeps
// the type of the row.
type UpdateInput struct {
	Name                      patch.Value[string]
	Description               patch.Value[string]
	Type                      patch.Value[string]
	Settings                  patch.Value[[]byte]
	MetricPresetID            patch.Value[entity.MetricPresetID]
	TargetSessionTypes        patch.Value[[]string]
	InitialGracePeriodSeconds patch.Value[int]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name.IsOmitted() && in.Description.IsOmitted() && in.Type.IsOmitted() && in.Settings.IsOmitted() &&
		in.MetricPresetID.IsOmitted() && in.TargetSessionTypes.IsOmitted() && in.InitialGracePeriodSeconds.IsOmitted()
}

// Validate checks the input except the settings and the preset the row ends up with, which
// the store checks against the row.
func (in UpdateInput) Validate() error {
	for _, f := range []struct {
		name string
		null bool
	}{
		{"name", in.Name.IsNull()}, {"type", in.Type.IsNull()}, {"settings", in.Settings.IsNull()},
		{"targetSessionTypes", in.TargetSessionTypes.IsNull()}, {"initialGracePeriodSeconds", in.InitialGracePeriodSeconds.IsNull()},
	} {
		if f.null {
			return invalid(errcode.Update, f.name+" cannot be null")
		}
	}
	if v, ok := in.Name.Get(); ok {
		if err := checkName(errcode.Update, v); err != nil {
			return err
		}
	}
	if v, ok := in.Type.Get(); ok {
		if err := checkType(errcode.Update, v); err != nil {
			return err
		}
		if in.Settings.IsOmitted() {
			return invalid(errcode.Update, "a new type needs its settings")
		}
	}
	if v, ok := in.TargetSessionTypes.Get(); ok {
		if err := checkSessionTypes(errcode.Update, v); err != nil {
			return err
		}
	}
	if v, ok := in.InitialGracePeriodSeconds.Get(); ok {
		return checkGrace(errcode.Update, v)
	}
	return nil
}

// UpdateItem is one checker of a partial bulk update.
type UpdateItem struct {
	ID    entity.IdleCheckerID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.IdleCheckerID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// CheckPresetFor returns invalid input when a utilization checker has no metric preset, or
// another checker has one: the database holds `(type = 'utilization') = (metric_preset_id IS
// NOT NULL)`.
func CheckPresetFor(op errcode.Operation, typ string, hasPreset bool) error {
	return checkPresetFor(op, typ, hasPreset)
}

func checkPresetFor(op errcode.Operation, typ string, hasPreset bool) error {
	switch {
	case typ == TypeUtilization && !hasPreset:
		return invalid(op, "a utilization idle checker needs a metric preset")
	case typ != TypeUtilization && hasPreset:
		msg := fmt.Sprintf("an idle checker of type %q takes no metric preset", typ)
		if op == errcode.Update {
			msg += "; send metricPresetId: null with the type to drop the preset"
		}
		return invalid(op, msg)
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func checkName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("name has %d characters, not 1 to %d", n, MaxNameLength))
	}
	return nil
}

func checkType(op errcode.Operation, typ string) error {
	if n := utf8.RuneCountInString(typ); n < 1 || n > MaxTypeLength {
		return invalid(op, fmt.Sprintf("type has %d characters, not 1 to %d", n, MaxTypeLength))
	}
	return nil
}

func checkSessionTypes(op errcode.Operation, types []string) error {
	if len(types) == 0 {
		return invalid(op, "at least one target session type is needed")
	}
	seen := map[string]struct{}{}
	for _, t := range types {
		if !slices.Contains(SessionTypes(), t) {
			return invalid(op, fmt.Sprintf("%q is not a session type", t))
		}
		if _, dup := seen[t]; dup {
			return invalid(op, fmt.Sprintf("session type %q is named twice", t))
		}
		seen[t] = struct{}{}
	}
	return nil
}

func checkGrace(op errcode.Operation, seconds int) error {
	if seconds < 0 || seconds > maxInt32 {
		return invalid(op, fmt.Sprintf("initial grace period %d is outside 0 to %d", seconds, maxInt32))
	}
	return nil
}

const maxInt32 = 1<<31 - 1

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, each checker once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.IdleCheckerID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no idle checker is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d idle checkers are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.IdleCheckerID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("idle checker %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	Type      *query.StringFilter
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter

	// Labels is the condition on the labels of the idle checker.
	Labels *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
	OrderType
)

// String returns the name of the order field as the API spells it.
func (f OrderField) String() string {
	switch f {
	case OrderCreatedAt:
		return "created_at"
	case OrderUpdatedAt:
		return "updated_at"
	case OrderName:
		return "name"
	case OrderType:
		return "type"
	}
	return "unknown"
}

// SearchInput is the input of the global search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// InvalidInput is the invalid input error of the operation on an idle checker.
func InvalidInput(op errcode.Operation, msg string) error { return invalid(op, msg) }
