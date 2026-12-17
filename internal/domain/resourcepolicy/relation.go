package resourcepolicy

import (
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// UserRole is the role of a user in the filter of the users of a policy: superadmin, admin,
// user or monitor.
type UserRole string

// ProjectKind is the type of a project in the filter of the projects of a policy: general,
// model-store or personal.
type ProjectKind string

// UserFilter is the filter on the fields of a user that uses a policy. The conditions that are
// set apply together.
type UserFilter struct {
	EntityID         *query.UUIDFilter
	Username         *query.StringFilter
	Email            *query.StringFilter
	FullName         *query.StringFilter
	Description      *query.StringFilter
	IntegrationName  *query.StringFilter
	DomainID         *query.UUIDFilter
	ResourcePolicyID *query.UUIDFilter
	StoragePolicyID  *query.UUIDFilter
	StorageProfileID *query.UUIDFilter
	SessionProfileID *query.UUIDFilter
	Role             *query.EnumFilter[UserRole]
	State            *query.EnumFilter[lifecycle.State]
	DesiredState     *query.EnumFilter[lifecycle.DesiredState]
	IsActive         *bool
	EmailVerified    *bool
	CreatedAt        *query.TimeFilter
	UpdatedAt        *query.TimeFilter

	ContainerUID       *query.IntFilter
	ContainerMainGid   *query.IntFilter
	TotpActivated      *bool
	TotpActivatedAt    *query.TimeFilter
	NeedPasswordChange *bool
}

// ProjectFilter is the filter on the fields of a project that uses a policy. The conditions
// that are set apply together.
type ProjectFilter struct {
	EntityID         *query.UUIDFilter
	Name             *query.StringFilter
	Description      *query.StringFilter
	IntegrationName  *query.StringFilter
	DomainID         *query.UUIDFilter
	CreatorID        *query.UUIDFilter
	ResourcePolicyID *query.UUIDFilter
	StoragePolicyID  *query.UUIDFilter
	StorageProfileID *query.UUIDFilter
	SessionProfileID *query.UUIDFilter
	Type             *query.EnumFilter[ProjectKind]
	State            *query.EnumFilter[lifecycle.State]
	DesiredState     *query.EnumFilter[lifecycle.DesiredState]
	CreatedAt        *query.TimeFilter
	UpdatedAt        *query.TimeFilter
}

// DomainFilter is the filter on the fields of a domain that uses a policy. The conditions that
// are set apply together.
type DomainFilter struct {
	EntityID     *query.UUIDFilter
	Name         *query.StringFilter
	Description  *query.StringFilter
	State        *query.EnumFilter[lifecycle.State]
	DesiredState *query.EnumFilter[lifecycle.DesiredState]
	CreatedAt    *query.TimeFilter
	UpdatedAt    *query.TimeFilter
}
