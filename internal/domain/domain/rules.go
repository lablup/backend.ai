package domain

import (
	"fmt"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// MaxDescriptionLength is the length limit of a description in characters, the size of
// the `domains.description` column.
const MaxDescriptionLength = 512

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// The columns of a domain that the table requires and the API does not take. A database
// default filled them once; a create writes them (BEP-1086).
const (
	emptyJSONObject = "{}"
	// legacyStatus is the value of the `status` column of a live domain.
	legacyStatus = "active"
)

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
	Name                    entity.DomainName
	Description             *string
	IsActive                bool
	Status                  string
	TotalResourceSlots      []byte
	AllowedVfolderHosts     []byte
	AllowedDockerRegistries []string
	Dotfiles                []byte
	DesiredState            DesiredState
	State                   State
}

// Row returns the row of a create. A new domain is ready.
func (in CreateInput) Row() NewRow {
	return NewRow{
		Name:                    in.Name,
		Description:             in.Description,
		IsActive:                true,
		Status:                  legacyStatus,
		TotalResourceSlots:      []byte(emptyJSONObject),
		AllowedVfolderHosts:     []byte(emptyJSONObject),
		AllowedDockerRegistries: []string{},
		Dotfiles:                []byte{},
		DesiredState:            DesiredReady,
		State:                   StateReady,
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
func CheckUpdatable(cur DesiredState) error {
	if cur == DesiredPurged {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("the domain is purged")
	}
	return nil
}

// Request is a change of the lifetime the API accepts. It changes DesiredState only.
type Request int

// The requests.
const (
	RequestSoftDelete Request = iota
	RequestRestore
	RequestPurge
)

// Operation is the errcode operation of the request.
func (r Request) Operation() errcode.Operation {
	switch r {
	case RequestRestore:
		return errcode.Restore
	case RequestPurge:
		return errcode.Purge
	default:
		return errcode.SoftDelete
	}
}

// Next returns the desired state the request leads to from cur. The result equals cur
// when the request changes nothing: a repeated request returns the same domain. A
// request the state does not allow is a conflict:
//
//   - soft delete: ready becomes deleted; a purged domain conflicts.
//   - restore: deleted becomes ready; a purged domain conflicts.
//   - purge: deleted becomes purged; a ready domain conflicts.
//
// The fixed queries of the store carry the same rule in their WHERE clause; Next
// decides what a query that matched no row means.
func (r Request) Next(cur DesiredState) (DesiredState, error) {
	conflict := func(msg string) error {
		return errcode.NewEntity(Type(), r.Operation(), errcode.Conflict).WithMsg(msg)
	}
	switch r {
	case RequestSoftDelete:
		if cur == DesiredPurged {
			return cur, conflict("the domain is purged")
		}
		return DesiredDeleted, nil
	case RequestRestore:
		if cur == DesiredPurged {
			return cur, conflict("the domain is purged")
		}
		return DesiredReady, nil
	case RequestPurge:
		if cur == DesiredReady {
			return cur, conflict("the domain is not soft deleted")
		}
		return DesiredPurged, nil
	}
	return cur, errcode.NewEntity(Type(), errcode.Update, errcode.Internal).WithMsg("unknown request")
}

// Failure is a domain a partial bulk operation did not process and the reason.
type Failure struct {
	ID  entity.DomainID
	Err error
}

// PartialBulkResult is the answer of a partial bulk operation: the domains processed, as
// they stand after it, and the ones that were not, each with its reason. A failed item is
// not an error of the operation.
type PartialBulkResult struct {
	Successes []Domain
	Failed    []Failure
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
