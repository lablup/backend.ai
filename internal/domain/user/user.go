package user

import (
	"net/netip"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

// Role is the system role of a user, the value of `users.role`.
type Role string

// The roles.
const (
	RoleSuperadmin Role = "superadmin"
	RoleAdmin      Role = "admin"
	RoleUser       Role = "user"
	RoleMonitor    Role = "monitor"
)

// Valid reports whether r is one of the four roles.
func (r Role) Valid() bool {
	switch r {
	case RoleSuperadmin, RoleAdmin, RoleUser, RoleMonitor:
		return true
	}
	return false
}

// Privileged reports whether r is a role only a superadmin may give or change.
func (r Role) Privileged() bool { return r == RoleSuperadmin || r == RoleMonitor }

// User is a user as the layers exchange it. The password hash and the TOTP key are not here.
type User struct {
	ID          entity.UserID
	Username    string
	Email       string
	FullName    *string
	Description *string
	// IntegrationName is the name of the external account the user is linked to.
	IntegrationName *string
	Role            Role
	DomainID        entity.DomainID

	ResourcePolicyID entity.ResourcePolicyID
	StoragePolicyID  entity.StoragePolicyID
	StorageProfileID *entity.StorageProfileID
	SessionProfileID *entity.SessionProfileID

	IsActive      bool
	EmailVerified bool
	// Password is nil for a user with no password.
	Password         *Password
	AllowedClientIPs []netip.Prefix
	TOTP             TOTP
	ContainerUID     *int32
	ContainerMainGID *int32

	State        lifecycle.State
	DesiredState lifecycle.DesiredState
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Password is what the API shows of a password: no hash.
type Password struct {
	ChangeRequired bool
	ChangedAt      time.Time
}

// TOTP is what the API shows of the TOTP state.
type TOTP struct {
	Activated   bool
	ActivatedAt *time.Time
}

// Type is the entity type of a user.
func Type() entity.Type { return entity.UserKind{}.Type() }

// PasswordHasher turns a password into the value `users.password` stores.
type PasswordHasher interface {
	Hash(plain string) (string, error)
}
