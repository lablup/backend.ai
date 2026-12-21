package userstore_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/user"
)

func (e env) createLoginUser(t *testing.T, in user.CreateInput) (user.User, error) {
	t.Helper()
	var out user.User
	ctx := requestctx.WithActor(context.Background(), requestctx.WorkerActor())
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		var err error
		out, err = e.store.CreateLoginUser(ctx, tx, in)
		return err
	})
	return out, err
}

func TestCreateLoginUserMakesAUserWithTheStepsOfACreate(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	name := "u" + suffix()
	u, err := e.createLoginUser(t, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name, Role: ptr(user.RoleAdmin), IsActive: ptr(false)})
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != user.RoleAdmin || u.IsActive || u.Password != nil {
		t.Fatalf("user = role %q active %v password %v, want an inactive admin with no password", u.Role, u.IsActive, u.Password)
	}
	if n := e.count(t, `SELECT count(*) FROM projects WHERE creator_id = $1 AND type = 'personal'`, u.ID.UUID()); n != 1 {
		t.Fatalf("personal projects = %d, want 1", n)
	}
}

func TestCreateLoginUserRefusesAPrivilegedRoleAPasswordAndNamedProjects(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	password := "secret-password-1"
	for name, in := range map[string]user.CreateInput{
		"superadmin": {Role: ptr(user.RoleSuperadmin)},
		"monitor":    {Role: ptr(user.RoleMonitor)},
		"password":   {Role: ptr(user.RoleUser), Password: &password},
		"projects":   {Role: ptr(user.RoleUser), ProjectIDs: []entity.ProjectID{e.project(t, d, "general")}},
	} {
		n := "u" + suffix()
		in.DomainID, in.Username, in.Email, in.IsActive = d, n, n+"@example.com", ptr(true)
		_, err := e.createLoginUser(t, in)
		var ec *errcode.Error
		if !errorsAs(err, &ec) || ec.Kind != errcode.InvalidInput {
			t.Errorf("%s: err = %v, want InvalidInput", name, err)
		}
		if c := e.count(t, `SELECT count(*) FROM users WHERE username = $1`, n); c != 0 {
			t.Errorf("%s: the user was created", name)
		}
	}
}
