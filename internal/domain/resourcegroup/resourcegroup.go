package resourcegroup

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// SessionType is a session type a resource group takes, as the database stores it.
type SessionType string

// The session types a resource group takes.
const (
	SessionInteractive SessionType = "interactive"
	SessionBatch       SessionType = "batch"
	SessionInference   SessionType = "inference"
)

// ResourceGroup is a resource group as the layers exchange it.
type ResourceGroup struct {
	ID                  entity.ResourceGroupID
	Name                string
	Description         *string
	IsActive            bool
	IsPublic            bool
	IsDefault           bool
	UseHostNetwork      bool
	SchedulingProfileID entity.SchedulingProfileID
	SessionProfileID    *entity.SessionProfileID
	AllowedSessionTypes []SessionType
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// Slot is the quantity of one resource slot. Quantity is a decimal in the text form of
// PostgreSQL numeric.
type Slot struct {
	Name     string
	Quantity string
}

// Info is the resources of a resource group, computed on read from its agents.
type Info struct {
	// ID is the resource group the resources belong to.
	ID entity.ResourceGroupID
	// Capacity is the sum of the agents that are alive and schedulable.
	Capacity []Slot
	// Used is the sum of the resources used on every alive agent.
	Used []Slot
	// Free is Capacity minus the Used of the schedulable agents.
	Free []Slot
	// MaxPerNode is the largest capacity minus used one alive, schedulable agent has, for each slot.
	MaxPerNode []Slot
}

// Type is the entity type of a resource group.
func Type() entity.Type { return entity.ResourceGroupKind{}.Type() }
