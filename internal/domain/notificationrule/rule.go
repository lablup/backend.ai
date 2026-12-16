package notificationrule

import (
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// The sizes of the columns.
const (
	MaxNameLength     = 256
	MaxRuleTypeLength = 256
	MaxTemplateLength = 65536
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// Rule is a notification rule as the layers exchange it. The read position of the sender is
// not part of it.
type Rule struct {
	ID              entity.NotificationRuleID
	Name            string
	Description     *string
	RuleType        string
	ChannelID       entity.NotificationChannelID
	MessageTemplate string
	Enabled         bool
	// CreatedBy is nil after the user is purged.
	CreatedBy *entity.UserID
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Type is the entity type of a notification rule.
func Type() entity.Type { return entity.NotificationRuleKind{}.Type() }

// CreateInput is the input of a create.
type CreateInput struct {
	Name            string
	Description     *string
	RuleType        string
	ChannelID       entity.NotificationChannelID
	MessageTemplate string
	// Enabled is nil for the default, true.
	Enabled *bool
}

// Validate checks the lengths, the rule type and the template.
func (in CreateInput) Validate() error {
	if err := checkLength(errcode.Create, "name", in.Name, bounds{1, MaxNameLength}); err != nil {
		return err
	}
	if err := checkLength(errcode.Create, "rule_type", in.RuleType, bounds{1, MaxRuleTypeLength}); err != nil {
		return err
	}
	if err := checkLength(errcode.Create, "message_template", in.MessageTemplate, bounds{0, MaxTemplateLength}); err != nil {
		return err
	}
	return CheckTemplate(errcode.Create, in.RuleType, in.MessageTemplate)
}

// UpdateInput is the input of an update. A field that is omitted stays. The rule type and the
// channel do not change.
type UpdateInput struct {
	Name            *string
	Description     patch.Value[string]
	MessageTemplate *string
	Enabled         *bool
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name == nil && in.Description.IsOmitted() && in.MessageTemplate == nil && in.Enabled == nil
}

// Validate checks the lengths. The template is checked against the rule type of the row by
// CheckTemplate.
func (in UpdateInput) Validate() error {
	if in.Name != nil {
		if err := checkLength(errcode.Update, "name", *in.Name, bounds{1, MaxNameLength}); err != nil {
			return err
		}
	}
	if in.MessageTemplate != nil {
		return checkLength(errcode.Update, "message_template", *in.MessageTemplate, bounds{0, MaxTemplateLength})
	}
	return nil
}

// UpdateItem is one rule of an update, the item the standard update takes.
type UpdateItem struct {
	ID    entity.NotificationRuleID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.NotificationRuleID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each rule once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.NotificationRuleID) error {
	switch {
	case len(ids) == 0:
		return Invalid(op, "no notification rule is named")
	case len(ids) > MaxBulkItems:
		return Invalid(op, fmt.Sprintf("%d notification rules are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.NotificationRuleID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return Invalid(op, fmt.Sprintf("notification rule %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// ChannelMissing is the error of a create that names a channel that does not exist.
func ChannelMissing() error {
	return Invalid(errcode.Create, "the channel does not exist")
}

// Invalid is the invalid input error of an operation on a notification rule.
func Invalid(op errcode.Operation, msg string) *errcode.Error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// bounds is the length range of a column, in characters.
type bounds struct{ lo, hi int }

func checkLength(op errcode.Operation, field, v string, b bounds) error {
	if n := utf8.RuneCountInString(v); n < b.lo || n > b.hi {
		return Invalid(op, fmt.Sprintf("%s has %d characters, not between %d and %d", field, n, b.lo, b.hi))
	}
	return nil
}
