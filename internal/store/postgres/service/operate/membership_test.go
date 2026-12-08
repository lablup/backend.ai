package operate_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/graph"
	rbacstore "github.com/lablup/backend.ai/internal/store/postgres/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
)

const (
	typeFolder  entity.Type = "vfolder"
	typeProject entity.Type = "project"
)

// membershipWorld is a folder owned by one project and a second project the folder is
// moved into, with the permission graph and the roles of the real reader.
type membershipWorld struct {
	h      *harness
	folder entity.RuntimeID
	owner  entity.RuntimeID
	target entity.RuntimeID
	seq    int
}

func newMembershipWorld(t *testing.T) *membershipWorld {
	t.Helper()
	h := newHarness(t)
	global, err := rbacstore.LoadGlobalID(t.Context(), h.pool)
	if err != nil {
		t.Fatal(err)
	}
	h.env.Gate = rbacstore.NewGate(rbacstore.NewReader(), global)
	w := &membershipWorld{
		h:      h,
		folder: entity.RuntimeID{Type: typeFolder, UUID: uuid.Must(uuid.NewV7())},
		owner:  entity.RuntimeID{Type: typeProject, UUID: uuid.Must(uuid.NewV7())},
		target: entity.RuntimeID{Type: typeProject, UUID: uuid.Must(uuid.NewV7())},
	}
	err = postgres.InTx(t.Context(), h.pool, func(tx pgx.Tx) error {
		g := graph.New()
		for _, scope := range []entity.RuntimeID{w.owner, w.target} {
			if err := g.ProvisionGlobal(t.Context(), tx, scope); err != nil {
				return err
			}
		}
		return g.ProvisionIn(t.Context(), tx, w.folder, []entity.RuntimeID{w.owner})
	})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// roleOn is the scope a role belongs to and the entity type its permissions are on.
type roleOn struct {
	scope   entity.RuntimeID
	subject entity.Type
}

// grant gives the user a role of the scope that holds the bits on the subject type.
func (w *membershipWorld) grant(t *testing.T, user entity.UserID, on roleOn, bits ...rbac.Permission) {
	t.Helper()
	w.seq++
	var role uuid.UUID
	err := w.h.pool.QueryRow(t.Context(), `INSERT INTO roles (name, status, scope_type, scope_id) VALUES ($1, 'active', $2, $3) RETURNING id`,
		fmt.Sprintf("role-%d", w.seq), string(on.scope.Type), on.scope.UUID).Scan(&role)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bits {
		if _, err := w.h.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
			role, string(on.subject), int16(b)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.h.pool.Exec(t.Context(), `INSERT INTO user_roles (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
}

// updater is the context of a user who may update the folder when onFolder is true, and
// the project it moves into when onTarget is true.
func (w *membershipWorld) updater(t *testing.T, name string, onFolder, onTarget bool) context.Context {
	t.Helper()
	user := w.h.newUser(t, name)
	if onFolder {
		w.grant(t, user, roleOn{w.owner, typeFolder}, rbac.PermissionUpdate)
	}
	if onTarget {
		w.grant(t, user, roleOn{w.target, typeProject}, rbac.PermissionUpdate)
	}
	return ctxOfUser(rbac.User, user)
}

func (w *membershipWorld) call(ctx context.Context, add bool) error {
	_, err := operate.Membership(ctx, w.h.env, operate.MembershipCall[string]{
		Op:     rbac.MembershipOp{Operation: op()},
		Entity: w.folder,
		Scopes: []entity.RuntimeID{w.target},
		Body: func(ctx context.Context, tx pgx.Tx) (string, error) {
			if add {
				return "", graph.New().AddMembership(ctx, tx, []entity.RuntimeID{w.target}, []entity.RuntimeID{w.folder})
			}
			return "", graph.New().RemoveMembership(ctx, tx, []entity.RuntimeID{w.target}, []entity.RuntimeID{w.folder})
		},
	})
	return err
}

// reads reports whether the user reads the folder.
func (w *membershipWorld) reads(t *testing.T, user entity.UserID) bool {
	t.Helper()
	ctx := ctxOfUser(rbac.User, user)
	err := postgres.InTx(t.Context(), w.h.pool, func(tx pgx.Tx) error {
		return w.h.env.Gate.Single(ctx, tx, rbac.SingleOp{Operation: rbac.Operation{
			EntityType: typeFolder, Permission: rbac.PermissionRead, CodeOperation: op().CodeOperation,
		}}, w.folder)
	})
	return err == nil
}

func TestMembership(t *testing.T) {
	t.Run("an entity put into a scope is read through the scope", func(t *testing.T) {
		w := newMembershipWorld(t)
		reader := w.h.newUser(t, "reader")
		w.grant(t, reader, roleOn{w.target, typeFolder}, rbac.PermissionRead)
		if w.reads(t, reader) {
			t.Fatal("the reader reads the folder before it is in the scope")
		}
		if err := w.call(w.updater(t, "both", true, true), true); err != nil {
			t.Fatal(err)
		}
		if !w.reads(t, reader) {
			t.Fatal("the reader does not read the folder through the scope")
		}
		row := wantLogCount(t, w.h, 1)[0]
		wantRow(t, row, "membership", "success")
		wantEntity(t, row, "vfolder", w.folder.UUID)
		wantScopeRows(t, row, scopeText("project", w.target.UUID))
	})
	t.Run("an entity taken out of the scope is not read through it", func(t *testing.T) {
		w := newMembershipWorld(t)
		reader := w.h.newUser(t, "reader")
		w.grant(t, reader, roleOn{w.target, typeFolder}, rbac.PermissionRead)
		ctx := w.updater(t, "both", true, true)
		if err := w.call(ctx, true); err != nil {
			t.Fatal(err)
		}
		if err := w.call(ctx, false); err != nil {
			t.Fatal(err)
		}
		if w.reads(t, reader) {
			t.Fatal("the reader still reads the folder through the scope")
		}
		rows := wantLogCount(t, w.h, 2)
		wantRow(t, rows[0], "membership", "success")
		wantRow(t, rows[1], "membership", "success")
	})
	for _, c := range []struct {
		name               string
		onFolder, onTarget bool
	}{
		{"update on the entity only is refused", true, false},
		{"update on the scope only is refused", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newMembershipWorld(t)
			reader := w.h.newUser(t, "reader")
			w.grant(t, reader, roleOn{w.target, typeFolder}, rbac.PermissionRead)
			err := w.call(w.updater(t, "one", c.onFolder, c.onTarget), true)
			wantCode(t, err, "domain_update_forbidden")
			if w.reads(t, reader) {
				t.Fatal("a refused request moved the folder")
			}
			row := wantLogCount(t, w.h, 1)[0]
			wantRow(t, row, "membership", "denied")
			wantEntity(t, row, "vfolder", w.folder.UUID)
			wantScopeRows(t, row, scopeText("project", w.target.UUID))
		})
	}
	t.Run("a failed body leaves the graph and records the failure", func(t *testing.T) {
		w := newMembershipWorld(t)
		reader := w.h.newUser(t, "reader")
		w.grant(t, reader, roleOn{w.target, typeFolder}, rbac.PermissionRead)
		_, err := operate.Membership(w.updater(t, "both", true, true), w.h.env, operate.MembershipCall[string]{
			Op:     rbac.MembershipOp{Operation: op()},
			Entity: w.folder,
			Scopes: []entity.RuntimeID{w.target},
			Body: func(ctx context.Context, tx pgx.Tx) (string, error) {
				if err := graph.New().AddMembership(ctx, tx, []entity.RuntimeID{w.target}, []entity.RuntimeID{w.folder}); err != nil {
					return "", err
				}
				return "", ErrBody
			},
		})
		if err == nil {
			t.Fatal("the failure was not returned")
		}
		if w.reads(t, reader) {
			t.Fatal("a failed body moved the folder")
		}
		wantRow(t, wantLogCount(t, w.h, 1)[0], "membership", "error")
	})
	t.Run("no scope is invalid input and leaves no row", func(t *testing.T) {
		w := newMembershipWorld(t)
		_, err := operate.Membership(ctxOf(rbac.Superadmin), w.h.env, operate.MembershipCall[string]{
			Op:     rbac.MembershipOp{Operation: op()},
			Entity: w.folder,
			Body:   write("v", false),
		})
		wantCode(t, err, "domain_update_bad-request")
		wantWrites(t, w.h)
		wantLogCount(t, w.h, 0)
	})
}
