package domain

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// DesiredState is the lifetime of a domain the API requested. The API writes it.
type DesiredState string

// The desired states.
const (
	DesiredReady   DesiredState = "ready"
	DesiredDeleted DesiredState = "deleted"
	DesiredPurged  DesiredState = "purged"
)

// State is the progress of a domain the worker recorded, following DesiredState.
type State string

// The states.
const (
	StateReady   State = "ready"
	StateDeleted State = "deleted"
	StatePurging State = "purging"
)

// Domain is a domain as the layers exchange it.
type Domain struct {
	ID           entity.DomainID
	Name         entity.DomainName
	Description  *string
	IsDefault    bool
	DesiredState DesiredState
	State        State
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Type is the entity type of a domain.
func Type() entity.Type { return entity.DomainKind{}.Type() }
