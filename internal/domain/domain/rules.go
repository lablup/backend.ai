package domain

import (
	"fmt"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// MaxDescriptionLength is the length limit of a description in characters, the size of
// the `domains.description` column.
const MaxDescriptionLength = 512

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// CreateInput is the input of a create.
type CreateInput struct {
	Name        entity.DomainName
	Description *string
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	return checkDescription(errcode.Create, in.Description)
}

// NewRow is the row a create writes: the input and the values of the columns the API
// does not take.
type NewRow struct {
	Name         entity.DomainName
	Description  *string
	DesiredState lifecycle.DesiredState
	State        State
}

// Row returns the row of a create. A new domain is ready.
func (in CreateInput) Row() NewRow {
	return NewRow{
		Name:         in.Name,
		Description:  in.Description,
		DesiredState: lifecycle.DesiredReady,
		State:        StateReady,
	}
}

// UpdateInput is the input of an update. A field left out stays, and a field set to null
// is cleared where the field allows it: the name does not.
type UpdateInput struct {
	Name        patch.Value[entity.DomainName]
	Description patch.Value[string]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool { return in.Name.IsOmitted() && in.Description.IsOmitted() }

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.Name.IsNull() {
		return errcode.NewEntity(Type(), errcode.Update, errcode.InvalidInput).WithMsg("name cannot be null")
	}
	if d, ok := in.Description.Get(); ok {
		return checkDescription(errcode.Update, &d)
	}
	return nil
}

// Resolved is a domain name and the domain it names.
type Resolved struct {
	Name entity.DomainName
	ID   entity.DomainID
}

// UpdateItem is one domain of a partial bulk update.
type UpdateItem struct {
	ID    entity.DomainID
	Input UpdateInput
}

func checkDescription(op errcode.Operation, d *string) error {
	if d == nil {
		return nil
	}
	if n := utf8.RuneCountInString(*d); n > MaxDescriptionLength {
		return errcode.NewEntity(Type(), op, errcode.InvalidInput).
			WithMsg(fmt.Sprintf("description has %d characters, over the limit %d", n, MaxDescriptionLength))
	}
	return nil
}

// CheckUpdatable returns a conflict for a purged domain, which no update changes.
func CheckUpdatable(cur lifecycle.DesiredState) error {
	if cur == lifecycle.DesiredPurged {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("the domain is purged")
	}
	return nil
}

// Lifecycle is the table of the lifetime transitions of a domain.
func Lifecycle() lifecycle.Lifecycle { return lifecycle.New(Type()) }

// SoftDeleteTransition is the transition of a soft delete.
func SoftDeleteTransition() lifecycle.Transition {
	return lifecycle.Transition{Operation: SoftDeleteOperation(), To: lifecycle.DesiredDeleted}
}

// RestoreTransition is the transition of a restore.
func RestoreTransition() lifecycle.Transition {
	return lifecycle.Transition{Operation: RestoreOperation(), To: lifecycle.DesiredReady}
}

// PurgeTransition is the transition of a purge request.
func PurgeTransition() lifecycle.Transition {
	return lifecycle.Transition{Operation: PurgeOperation(), To: lifecycle.DesiredPurged}
}

// ValidateBulkNames checks the names of a lookup: at least one, at most MaxBulkItems, and
// each name once.
func ValidateBulkNames(names []entity.DomainName) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), errcode.Read, errcode.InvalidInput).WithMsg(msg)
	}
	switch {
	case len(names) == 0:
		return invalid("no domain name is given")
	case len(names) > MaxBulkItems:
		return invalid(fmt.Sprintf("%d domain names are given, over the limit %d", len(names), MaxBulkItems))
	}
	seen := make(map[entity.DomainName]struct{}, len(names))
	for _, n := range names {
		if _, ok := seen[n]; ok {
			return invalid(fmt.Sprintf("domain name %s is given twice", n))
		}
		seen[n] = struct{}{}
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each domain once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.DomainID) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
	}
	switch {
	case len(ids) == 0:
		return invalid("no domain is named")
	case len(ids) > MaxBulkItems:
		return invalid(fmt.Sprintf("%d domains are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.DomainID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(fmt.Sprintf("domain %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}
