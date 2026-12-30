package app

import (
	"bytes"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

type useWorld struct {
	pool            *pgxpool.Pool
	project         entity.ProjectID
	domain          entity.DomainID
	owner           entity.UserID
	session, server entity.RuntimeID
}

// assignPreset gives the user the role of the preset in the scope.
func (w useWorld) assignPreset(t *testing.T, user entity.UserID, preset string, scope entity.RuntimeID) {
	t.Helper()
	tag, err := w.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id)
		SELECT $1, r.id FROM roles r JOIN role_presets p ON p.id = r.role_preset_id
		WHERE p.name = $2 AND r.scope_type = $3 AND r.scope_id = $4`, user.UUID(), preset, string(scope.Type), scope.UUID)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("assign %s: %v, %v", preset, tag, err)
	}
}

// bits reads what the user holds on the session and on the deployment.
func (w useWorld) bits(t *testing.T, user entity.UserID) (rbac.Permission, rbac.Permission) {
	t.Helper()
	var got map[entity.RuntimeID]rbac.Permission
	err := pgx.BeginFunc(t.Context(), w.pool, func(tx pgx.Tx) error {
		var err error
		got, err = rbacstore.NewReader().Owned(t.Context(), tx, requestctx.ActorUser{ID: user, Role: rbac.User},
			[]entity.RuntimeID{w.session, w.server})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got[w.session], got[w.server]
}

func newUseWorld(t *testing.T) useWorld {
	t.Helper()
	w := useWorld{pool: dbtest.New(t)}
	var out, errOut bytes.Buffer
	args := []string{"apply", "../../../seeds/manager", "-postgres-url", dbtest.URL(t, w.pool)}
	if code := runSeed(t.Context(), args, seedProcess{getenv: noEnv, stdout: &out, stderr: &errOut}); code != 0 {
		t.Fatalf("seed = %d: %s", code, errOut.String())
	}
	w.domain = seed.NewDomain(t, w.pool, seed.Domain{})
	w.project = seed.NewProject(t, w.pool, seed.Project{Domain: w.domain})
	w.owner = seed.NewUser(t, w.pool, seed.User{Domain: w.domain})
	w.session = entity.RuntimeID{Type: entity.SessionKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
	w.server = entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
	// As a create does: in the project and in the scope of the owner.
	err := pgx.BeginFunc(t.Context(), w.pool, func(tx pgx.Tx) error {
		for _, id := range []entity.RuntimeID{w.session, w.server} {
			if err := graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{w.project.Runtime(), w.owner.Runtime()}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// The default roles of the seeds give the owner of a session USE, and give the admins of its
// project and domain no USE on it.
func TestDefaultRolesGiveUseToTheOwnerAndNoAdminOnASession(t *testing.T) {
	w := newUseWorld(t)
	projectAdmin := seed.NewUser(t, w.pool, seed.User{Domain: w.domain})
	w.assignPreset(t, projectAdmin, "project_admin", w.project.Runtime())
	domainAdmin := seed.NewUser(t, w.pool, seed.User{Domain: w.domain})
	w.assignPreset(t, domainAdmin, "domain_admin", w.domain.Runtime())
	full := rbac.PermissionFull()
	for name, tc := range map[string]struct {
		user                entity.UserID
		session, deployment rbac.Permission
	}{
		"owner":         {w.owner, full, full},
		"project admin": {projectAdmin, full &^ rbac.PermissionUse, full},
		"domain admin":  {domainAdmin, full &^ rbac.PermissionUse, full},
	} {
		if s, d := w.bits(t, tc.user); s != tc.session || d != tc.deployment {
			t.Errorf("%s: session %d, deployment %d, want %d and %d", name, s, d, tc.session, tc.deployment)
		}
	}
}

func TestReadAndUseDoNotAllowAnUpdate(t *testing.T) {
	w := newUseWorld(t)
	user := seed.NewUser(t, w.pool, seed.User{Domain: w.domain})
	on := entity.SessionKind{}.Type()
	seed.NewRole(t, w.pool, seed.Role{Scope: w.project.Runtime(), Users: []entity.UserID{user},
		Grants: []seed.Grant{{On: on, Perm: rbac.PermissionRead}, {On: on, Perm: rbac.PermissionUse}}})
	singletons, err := rbacstore.LoadSingletons(t.Context(), w.pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	actor := requestctx.ActorUser{ID: user, Role: rbac.User}
	ctx := requestctx.WithActor(t.Context(), requestctx.UserActor(actor, actor))
	err = pgx.BeginFunc(t.Context(), w.pool, func(tx pgx.Tx) error {
		return gate.Single(ctx, tx, session.UpdateOperation(), w.session)
	})
	if !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("update with READ and USE = %v, want Forbidden", err)
	}
	if s, _ := w.bits(t, user); s != rbac.PermissionRead|rbac.PermissionUse {
		t.Fatalf("bits = %d, want READ and USE", s)
	}
}
