package notificationchannel

import (
	"encoding/json"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// The sizes of the columns.
const (
	MaxNameLength = 256
	MaxTypeLength = 64
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// Channel is a notification channel as the layers exchange it. Settings holds the public
// values of the entity extension named by Type and no secret.
type Channel struct {
	ID          entity.NotificationChannelID
	Name        string
	Description *string
	Type        string
	Settings    entityext.Settings
	// SecretFields are the names of the secret fields that have a stored value, in name order.
	SecretFields []string
	Enabled      bool
	// CreatedBy is nil after the user is purged.
	CreatedBy *entity.UserID
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Type is the entity type of a notification channel.
func Type() entity.Type { return entity.NotificationChannelKind{}.Type() }

// CreateInput is the input of a create.
type CreateInput struct {
	Name        string
	Description *string
	Type        string
	// Settings is the JSON object of the settings of the entity extension.
	Settings json.RawMessage
	// Secret is the JSON object of the secret values; nil for none.
	Secret json.RawMessage
	// Enabled is nil for the default, true.
	Enabled *bool
}

// Validate checks the lengths of the input. The entity extension checks the settings and the
// secret.
func (in CreateInput) Validate() error {
	if err := checkLength(errcode.Create, "name", in.Name, MaxNameLength); err != nil {
		return err
	}
	if err := checkLength(errcode.Create, "type", in.Type, MaxTypeLength); err != nil {
		return err
	}
	if in.Settings == nil {
		return Invalid(errcode.Create, "settings is required")
	}
	return nil
}

// UpdateInput is the input of an update. A field that is omitted stays. The type does not
// change.
type UpdateInput struct {
	Name        *string
	Description patch.Value[string]
	// Settings replaces the settings whole; nil leaves them.
	Settings json.RawMessage
	// Secret holds the secret keys to change: a key that is left out stays and a key sent as
	// null is removed. Nil leaves the secret.
	Secret  json.RawMessage
	Enabled *bool
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name == nil && in.Description.IsOmitted() && in.Settings == nil && in.Secret == nil && in.Enabled == nil
}

// Validate checks the lengths of the input.
func (in UpdateInput) Validate() error {
	if in.Name != nil {
		return checkLength(errcode.Update, "name", *in.Name, MaxNameLength)
	}
	return nil
}

// UpdateItem is one channel of a partial bulk update.
type UpdateItem struct {
	ID    entity.NotificationChannelID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.NotificationChannelID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, each channel once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.NotificationChannelID) error {
	switch {
	case len(ids) == 0:
		return Invalid(op, "no notification channel is named")
	case len(ids) > MaxBulkItems:
		return Invalid(op, fmt.Sprintf("%d notification channels are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.NotificationChannelID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return Invalid(op, fmt.Sprintf("notification channel %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// HasRules is the conflict of a purge of a channel that a rule still uses.
func HasRules() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("the notification channel is still used by rules: purge them first")
}

// Invalid is the invalid input error of an operation on a notification channel.
func Invalid(op errcode.Operation, msg string) *errcode.Error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func checkLength(op errcode.Operation, field, v string, limit int) error {
	if n := utf8.RuneCountInString(v); n < 1 || n > limit {
		return Invalid(op, fmt.Sprintf("%s has %d characters, not between 1 and %d", field, n, limit))
	}
	return nil
}

// TypeMissing is the error of a channel type that is not registered.
func TypeMissing(name entityext.Name) error {
	return errcode.NewEntity(Type(), errcode.Read, errcode.NotFound).WithMsg("the channel type " + string(name) + " is not registered")
}
