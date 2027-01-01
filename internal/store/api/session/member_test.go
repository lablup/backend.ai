package sessionstore_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// joinOf is a join whose store admits every member.
type joinOf struct{ req rbac.MembershipRequirement }

func (j joinOf) Membership() rbac.MembershipRequirement { return j.req }

func (j joinOf) Admit(context.Context, pgx.Tx) ([]entity.UserID, error) { return j.req.Members, nil }

// A user that shares a resource group with the project joins it, and then passes the gate of a
// session create in the project and owns a session there.
func TestAUserJoinedAfterTheResourceGroupLinkCreatesASession(t *testing.T) {
	e := newEnvWithDriver(t, "kubernetes")
	e.provision(t)
	user := entity.NewID[entity.UserKind](e.NewUser(t))
	project := entity.NewID[entity.ProjectKind](e.Project)
	group := entity.RuntimeID{Type: entity.ResourceGroupKind{}.Type(), UUID: e.Group}
	e.Exec(t, `INSERT INTO roles (name, source, state, auto_assign, scope_type, scope_id) VALUES ('member-'||gen_random_uuid()::text, 'custom', 'ready', true, 'project', @p1)`,
		pgx.NamedArgs{"p1": e.Project})
	e.Exec(t, `INSERT INTO permissions (role_id, entity_type, permission) SELECT id, 'session', @p2 FROM roles WHERE scope_id = @p1`,
		pgx.NamedArgs{"p1": e.Project, "p2": int16(rbac.PermissionCreate)})
	if err := pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) error {
		g := graph.New()
		domain := entity.RuntimeID{Type: entity.DomainKind{}.Type(), UUID: e.Domain}
		if err := g.ProvisionIn(t.Context(), tx, user.Runtime(), []entity.RuntimeID{domain}); err != nil {
			return err
		}
		if err := g.ProvisionGlobal(t.Context(), tx, group); err != nil {
			return err
		}
		for _, scope := range []entity.RuntimeID{project.Runtime(), user.Runtime()} {
			if err := g.Govern(t.Context(), tx, graph.Link{Scope: scope, Entity: group}, rbac.PermissionRead); err != nil {
				return err
			}
			if err := g.WidenShare(t.Context(), tx, graph.Link{Scope: group, Entity: scope}, rbac.PermissionRead); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.Pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	env := pipeline.Env{Pools: db.NewPools(e.Pool, nil, nil, ""), Gate: gate, Audit: dropAudit{}, Positions: writepos.New()}

	joined, err := pipeline.Join(e.admin, env, joinOf{rbac.MembershipRequirement{
		Op:      rbac.MembershipOp{Operation: rbac.Operation{EntityType: user.Runtime().Type, Permission: rbac.PermissionCreate, ActionName: "join_project", CodeOperation: errcode.Create}},
		Project: project, Members: []entity.UserID{user},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(joined) != 1 || joined[0] != user {
		t.Fatalf("joined = %v, want %v", joined, user)
	}
	acting, _ := userCtx(rbac.User, user.UUID())
	if err := pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) error {
		return gate.Scope(acting, tx, session.CreateOperation(), []entity.RuntimeID{project.Runtime()})
	}); err != nil {
		t.Fatalf("session create gate of the joined user = %v", err)
	}
	image := entity.NewID[entity.ImageKind](e.Image)
	name := "joined-" + uuid.Must(uuid.NewV7()).String()[30:]
	if _, err := e.store.Create(e.admin, session.CreateInput{
		ProjectID: project, UserID: &user, Name: &name,
		ResourceGroupID: ptr(entity.NewID[entity.ResourceGroupKind](e.Group)),
		KernelGroup:     session.KernelGroupInput{ImageID: &image, Resources: []session.SlotInput{slot("cpu", "1")}},
	}); err != nil {
		t.Fatalf("session of the joined user = %v", err)
	}
}
