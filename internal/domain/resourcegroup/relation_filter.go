package resourcegroup

import "github.com/lablup/backend.ai/internal/domain/query"

// SessionFilter is the filter of the sessions of a resource group in the filter of the resource
// group search. It has the fields of the filter of the session search that the schema of a
// relation filter names, with the enum values as strings, because the packages of two entities
// do not import each other. The conditions that are set apply together.
type SessionFilter struct {
	EntityID          *query.UUIDFilter
	Name              *query.StringFilter
	Kind              *query.EnumFilter[string]
	IsPreemptible     *bool
	Tag               *query.StringFilter
	State             *query.EnumFilter[string]
	DesiredState      *query.EnumFilter[string]
	Result            *query.EnumFilter[string]
	NetworkType       *query.EnumFilter[string]
	NetworkID         *query.UUIDFilter
	ProjectID         *query.UUIDFilter
	UserID            *query.UUIDFilter
	ResourceGroupID   *query.UUIDFilter
	SessionGroupID    *query.UUIDFilter
	ReplicaID         *query.UUIDFilter
	RequestedStartsAt *query.TimeFilter
	StartedAt         *query.TimeFilter
	TerminatedAt      *query.TimeFilter
	CreatedAt         *query.TimeFilter
	UpdatedAt         *query.TimeFilter
	Tier              *query.IntFilter
	Priority          *query.IntFilter
	ClusterSize       *query.IntFilter
	BatchTimeoutSec   *query.IntFilter
}

// DeploymentFilter is the filter of the deployments of a resource group in the filter of the
// resource group search, as SessionFilter is for the sessions. The conditions that are set apply
// together.
type DeploymentFilter struct {
	ManagedBy           *query.EnumFilter[string]
	EntityID            *query.UUIDFilter
	Name                *query.StringFilter
	DomainID            *query.UUIDFilter
	ProjectID           *query.UUIDFilter
	ResourceGroupID     *query.UUIDFilter
	CreatorID           *query.UUIDFilter
	OwnerID             *query.UUIDFilter
	DesiredState        *query.EnumFilter[string]
	State               *query.EnumFilter[string]
	Strategy            *query.StringFilter
	OpenToPublic        *bool
	URL                 *query.StringFilter
	CreatedAt           *query.TimeFilter
	UpdatedAt           *query.TimeFilter
	TerminatedAt        *query.TimeFilter
	Tags                *query.StringFilter
	ReplicaCount        *query.IntFilter
	DesiredReplicaCount *query.IntFilter
}
