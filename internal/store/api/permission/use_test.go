package permissionstore_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// A role takes USE on a session and reads it back; USE on a type without it is invalid input.
func TestARoleTakesUseOnSessionsAndDeploymentsOnly(t *testing.T) {
	s := newScopes(t)
	store := newStore(t, s.pool)
	role := s.role(t, s.domain.Runtime())
	_, err := store.Add(adminContext(), permission.AddInput{RoleID: role, Items: []permission.Item{{EntityType: "vfolder", Bit: rbac.PermissionUse}}})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("USE on vfolder = %v, want InvalidInput", err)
	}
	items := []permission.Item{{EntityType: "session", Bit: rbac.PermissionUse}, {EntityType: "deployment", Bit: rbac.PermissionUse}}
	res, err := store.Add(adminContext(), permission.AddInput{RoleID: role, Items: items})
	if err != nil || len(res.Successes) != len(items) {
		t.Fatalf("add = %+v, %v", res, err)
	}
	lists, err := store.ListByRole(adminContext(), permission.RoleListInput{Roles: []entity.RoleID{role}})
	if err != nil || len(lists.Successes) != 1 {
		t.Fatalf("list = %+v, %v", lists, err)
	}
	var got []string
	for _, p := range lists.Successes[0].Page.Items {
		if p.Bit == rbac.PermissionUse {
			got = append(got, p.EntityType)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"deployment", "session"}) {
		t.Fatalf("USE is read on %v, want deployment and session", got)
	}
}
