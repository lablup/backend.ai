package project

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

// Kind is the type of a project, the value of `projects.type`.
type Kind string

// The project types.
const (
	KindGeneral    Kind = "general"
	KindModelStore Kind = "model-store"
	KindPersonal   Kind = "personal"
)

// The name and the description of the model-store project a domain create makes.
const (
	ModelStoreName        = "model-store"
	ModelStoreDescription = "Model Store"
)

// Project is a project as the layers exchange it.
type Project struct {
	ID               entity.ProjectID
	Name             string
	Description      *string
	IntegrationName  *string
	Type             Kind
	DomainID         entity.DomainID
	ResourcePolicyID *entity.ResourcePolicyID
	StoragePolicyID  *entity.StoragePolicyID
	StorageProfileID *entity.StorageProfileID
	SessionProfileID *entity.SessionProfileID
	// CreatorID is the owner of a personal project and the creator of the others.
	CreatorID    *entity.UserID
	State        lifecycle.State
	DesiredState lifecycle.DesiredState
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Type is the entity type of a project.
func Type() entity.Type { return entity.ProjectKind{}.Type() }
