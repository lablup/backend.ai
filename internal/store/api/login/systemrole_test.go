package loginstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/rbac"
	loginstore "github.com/lablup/backend.ai/internal/store/api/login"
)

func TestSystemRoleMapsTheThreeRolesAndRejectsAdmin(t *testing.T) {
	s := &loginstore.Store{}
	want := map[string]rbac.SystemRole{"superadmin": rbac.Superadmin, "monitor": rbac.Monitor, "user": rbac.User}
	for role, w := range want {
		if got, err := s.SystemRole(role); err != nil || got != w {
			t.Errorf("SystemRole(%q) = %v, %v; want %v", role, got, err, w)
		}
	}
	for _, role := range []string{"admin", "stranger"} {
		if _, err := s.SystemRole(role); err == nil {
			t.Errorf("SystemRole(%q) succeeded, want an error", role)
		}
	}
}
