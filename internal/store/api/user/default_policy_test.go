package userstore_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/user"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
)

func (e env) newUser(t *testing.T) (user.User, error) {
	t.Helper()
	d := newDomain(t, e.pool)
	name := "u" + suffix()
	return e.store.Create(e.admin, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name, Role: user.RoleUser, IsActive: true})
}

// A user made after the user default moved to another policy takes that policy, and the former
// default is no default.
func TestCreateTakesThePolicyThatBecameTheUserDefault(t *testing.T) {
	e := newEnv(t)
	// The marks move as the update of a policy moves them: the former holder loses the mark first.
	for _, table := range []string{"resource_policies", "storage_policies"} {
		if _, err := e.pool.Exec(t.Context(), `UPDATE `+table+` SET is_user_default = false`); err != nil {
			t.Fatal(err)
		}
	}
	var rpID, spID uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO resource_policies (name, is_user_default, default_for_unspecified) VALUES ('second', true, 'UNLIMITED') RETURNING id`).Scan(&rpID); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO storage_policies (name, is_user_default) VALUES ('second', true) RETURNING id`).Scan(&spID); err != nil {
		t.Fatal(err)
	}
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	provisionPolicies(t, e.pool, singletons.Global)
	newRP, newSP := entity.NewID[entity.ResourcePolicyKind](rpID), entity.NewID[entity.StoragePolicyKind](spID)
	u, err := e.newUser(t)
	if err != nil {
		t.Fatal(err)
	}
	if u.ResourcePolicyID != newRP || u.StoragePolicyID != newSP {
		t.Fatalf("policies = %v and %v, want %v and %v", u.ResourcePolicyID, u.StoragePolicyID, newRP, newSP)
	}
	if n := e.count(t, `SELECT count(*) FROM resource_policies WHERE is_user_default`); n != 1 {
		t.Fatalf("resource policies that are the user default = %d, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM storage_policies WHERE is_user_default`); n != 1 {
		t.Fatalf("storage policies that are the user default = %d, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM resource_policies WHERE name = 'user-default' AND NOT is_user_default`); n != 1 {
		t.Fatalf("the former default still has the mark")
	}
}

// With no policy that is the user default, the create is a 400 that names the missing kind.
func TestCreateWithoutADefaultPolicyNamesTheMissingKind(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct{ table, want string }{
		{"resource_policies", "resource policy"},
		{"storage_policies", "storage policy"},
	} {
		if _, err := e.pool.Exec(t.Context(), `UPDATE `+c.table+` SET is_user_default = false`); err != nil {
			t.Fatal(err)
		}
		_, err := e.newUser(t)
		if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), "no "+c.want+" is given") {
			t.Fatalf("create with no default %s = %v, want InvalidInput naming it", c.want, err)
		}
		if _, err := e.pool.Exec(t.Context(), `UPDATE `+c.table+` SET is_user_default = true WHERE name = 'user-default'`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.newUser(t); err != nil {
		t.Fatalf("create with both defaults back = %v", err)
	}
}
