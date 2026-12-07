package domain

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

// State is the progress of a domain the worker recorded, following the desired state.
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
	DesiredState lifecycle.DesiredState
	State        State
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Type is the entity type of a domain.
func Type() entity.Type { return entity.DomainKind{}.Type() }
