package loginstore

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/user"
)

// SystemRole maps the role of the user of a session, the value of users.role. An admin has no
// system role beyond a user: what it may do comes from its roles in the permission graph. An
// unknown value is an error.
func (s *Store) SystemRole(userRole string) (rbac.SystemRole, error) {
	switch user.Role(userRole) {
	case user.RoleSuperadmin:
		return rbac.Superadmin, nil
	case user.RoleMonitor:
		return rbac.Monitor, nil
	case user.RoleUser, user.RoleAdmin:
		return rbac.User, nil
	}
	return rbac.RoleUnknown, fmt.Errorf("the user of a session has the unknown role %q", userRole)
}
