package domain

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

// Domain is a domain as the layers exchange it.
type Domain struct {
	ID          entity.DomainID
	Name        entity.DomainName
	Description *string
	IsDefault   bool
	// ResourcePolicyID is the resource policy of the domain, nil for none.
	ResourcePolicyID *entity.ResourcePolicyID
	// State is ready or deleted, which the API changes, or purging, which the worker sets.
	State lifecycle.State
	// DesiredState is the purge request, lifecycle.NoRequest while there is none.
	DesiredState lifecycle.DesiredState
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Type is the entity type of a domain.
func Type() entity.Type { return entity.DomainKind{}.Type() }
