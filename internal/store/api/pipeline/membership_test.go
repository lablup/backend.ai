package pipeline_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// testMembership is a membership change whose store admits the members of admit, or
// every member when admit is nil, after running before. refuse refuses the change.
type testMembership struct {
	req    rbac.MembershipRequirement
	admit  []entity.UserID
	refuse error
	before bodyFn[string]
}

func (m testMembership) Membership() rbac.MembershipRequirement { return m.req }

func (m testMembership) Admit(ctx context.Context, tx pgx.Tx) ([]entity.UserID, error) {
	if m.before != nil {
		if _, err := m.before(ctx, tx); err != nil {
			return nil, err
		}
	}
	if m.refuse != nil {
		return nil, m.refuse
	}
	if m.admit != nil {
		return m.admit, nil
	}
	return m.req.Members, nil
}

// membershipWorld is a harness with a project in the permission graph. The users table
// is outside the tests: a member is a node and the role rows name its id only.
type membershipWorld struct {
	*harness
	project entity.ProjectID
}

// membershipDB is a testDB whose role rows name a user that the users table does not hold.
type membershipDB struct{ testDB }

func newMembershipDB(t *testing.T) membershipDB {
	t.Helper()
	d := newTestDB(t)
	if _, err := d.pool.Exec(t.Context(), `ALTER TABLE role_user_relations DROP CONSTRAINT fk_role_user_relations_user_id_users`); err != nil {
		t.Fatal(err)
	}
	return membershipDB{d}
}

// newMembershipWorld is a membershipWorld on a database no other world uses.
func newMembershipWorld(t *testing.T) *membershipWorld {
	t.Helper()
	return newMembershipDB(t).world(t)
}

func (d membershipDB) world(t *testing.T) *membershipWorld {
	t.Helper()
	w := &membershipWorld{harness: d.harness(t)}
	w.project = w.newProject(t)
	return w
}

func (w *membershipWorld) inTx(t *testing.T, fn func(tx pgx.Tx) error) {
	t.Helper()
	if err := dbtest.InTx(t, w.pool, fn); err != nil {
		t.Fatal(err)
	}
}

func (w *membershipWorld) newProject(t *testing.T) entity.ProjectID {
	t.Helper()
	p := entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))
	w.inTx(t, func(tx pgx.Tx) error { return graph.New().ProvisionGlobal(t.Context(), tx, p.Runtime()) })
	return p
}

func (w *membershipWorld) newMember(t *testing.T) entity.UserID {
	t.Helper()
	u := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	w.inTx(t, func(tx pgx.Tx) error { return graph.New().ProvisionGlobal(t.Context(), tx, u.Runtime()) })
	return u
}

// role is a role of a project with the auto_assign flag and the status.
type role struct {
	project    entity.ProjectID
	autoAssign bool
	status     string
}

func (w *membershipWorld) newRole(t *testing.T, r role) entity.RoleID {
	t.Helper()
	var id uuid.UUID
	err := w.pool.QueryRow(t.Context(),
		`INSERT INTO roles (name, source, scope_type, scope_id, auto_assign, state, deleted_at)
		 VALUES ($1, 'custom', 'project', $2, $3, $4::varchar, CASE WHEN $4::varchar = 'ready' THEN NULL ELSE now() END) RETURNING id`,
		"r-"+uuid.Must(uuid.NewV7()).String(), r.project.UUID(), r.autoAssign, r.status).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.RoleKind](id)
}

// share puts u on the project as a join of the Python manager does.
func (w *membershipWorld) share(t *testing.T, u entity.UserID) {
	t.Helper()
	w.inTx(t, func(tx pgx.Tx) error {
		return graph.New().ResetShare(t.Context(), tx, graph.Link{Scope: w.project.Runtime(), Entity: u.Runtime()}, rbac.PermissionRead)
	})
}

// own makes the project own u.
func (w *membershipWorld) own(t *testing.T, u entity.UserID) {
	t.Helper()
	w.inTx(t, func(tx pgx.Tx) error {
		return graph.New().CreatedIn(t.Context(), tx, u.Runtime(), []entity.RuntimeID{w.project.Runtime()})
	})
}

func (w *membershipWorld) grant(t *testing.T, u entity.UserID, r entity.RoleID) {
	t.Helper()
	if _, err := w.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, u.UUID(), r.UUID()); err != nil {
		t.Fatal(err)
	}
}

// linkThroughGroup links the project and u to one resource group, as the relations of a
// resource group do: each scope governs the group and the group holds the scope as a share.
// The project then reaches u through the group.
func (w *membershipWorld) linkThroughGroup(t *testing.T, u entity.UserID) {
	t.Helper()
	group := entity.RuntimeID{Type: "resource_group", UUID: uuid.Must(uuid.NewV7())}
	w.inTx(t, func(tx pgx.Tx) error {
		g := graph.New()
		if err := g.ProvisionGlobal(t.Context(), tx, group); err != nil {
			return err
		}
		for _, scope := range []entity.RuntimeID{w.project.Runtime(), u.Runtime()} {
			if err := g.Govern(t.Context(), tx, graph.Link{Scope: scope, Entity: group}, rbac.PermissionRead); err != nil {
				return err
			}
			if err := g.WidenShare(t.Context(), tx, graph.Link{Scope: group, Entity: scope}, rbac.PermissionRead); err != nil {
				return err
			}
		}
		return nil
	})
}

// wantShares checks the users the project holds as a share capped to READ on every field
// and nothing else.
func (w *membershipWorld) wantShares(t *testing.T, want ...entity.UserID) {
	t.Helper()
	w.wantUUIDs(t, uuidQuery{what: "shares", sql: `
		SELECT u.entity_id FROM entity_memberships em
		JOIN virtual_entities p ON p.id = em.virtual_entity_id
		JOIN virtual_entities u ON u.id = em.member_entity_id
		WHERE p.entity_type = 'project' AND p.entity_id = $1 AND u.entity_type = 'user' AND em.capped
		  AND (SELECT array_agg(c.permission::int ORDER BY c.permission) FROM entity_membership_caps c
		       WHERE c.membership_id = em.id AND c.all_fields) = '{1}'
		ORDER BY u.entity_id`, arg: w.project.UUID()}, sortedUUIDs(want))
}

// wantHeld checks the users the project holds in any form.
func (w *membershipWorld) wantHeld(t *testing.T, want ...entity.UserID) {
	t.Helper()
	w.wantUUIDs(t, uuidQuery{what: "held users", sql: `
		SELECT u.entity_id FROM entity_memberships em
		JOIN virtual_entities p ON p.id = em.virtual_entity_id
		JOIN virtual_entities u ON u.id = em.member_entity_id
		WHERE p.entity_type = 'project' AND p.entity_id = $1 AND u.entity_type = 'user'
		ORDER BY u.entity_id`, arg: w.project.UUID()}, sortedUUIDs(want))
}

func (w *membershipWorld) wantRoles(t *testing.T, u entity.UserID, want ...entity.RoleID) {
	t.Helper()
	w.wantUUIDs(t, uuidQuery{what: "roles of " + u.String(), sql: `SELECT role_id FROM role_user_relations WHERE user_id = $1 ORDER BY role_id`, arg: u.UUID()}, sortedUUIDs(want))
}

// uuidQuery is a query of ids with one argument, and what its rows are.
type uuidQuery struct {
	what, sql string
	arg       uuid.UUID
}

func (w *membershipWorld) wantUUIDs(t *testing.T, q uuidQuery, want []uuid.UUID) {
	t.Helper()
	rows, err := w.pool.Query(t.Context(), q.sql, q.arg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%s = %v, want %v", q.what, got, want)
	}
}

func sortedUUIDs[K entity.Kind](ids []entity.ID[K]) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	slices.SortFunc(out, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return out
}

func wantUsers(t *testing.T, got []entity.UserID, want ...entity.UserID) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("users = %v, want %v", got, want)
	}
}

// wantMembershipRow checks the kind, the action and the status of a row of a membership run.
func wantMembershipRow(t *testing.T, l logRow, action, status string) {
	t.Helper()
	if l.Kind != "membership" || l.ActionName != action || l.Status != status {
		t.Fatalf("row kind/action/status = %s/%s/%s, want membership/%s/%s", l.Kind, l.ActionName, l.Status, action, status)
	}
}

func joinOp() rbac.MembershipOp {
	return rbac.MembershipOp{Operation: rbac.Operation{EntityType: "user", Permission: rbac.PermissionCreate, ActionName: "join_project", CodeOperation: errcode.Create}}
}

func leaveOp() rbac.MembershipOp {
	return rbac.MembershipOp{Operation: rbac.Operation{EntityType: "user", Permission: rbac.PermissionHardDelete, ActionName: "leave_project", CodeOperation: errcode.Purge}}
}

func (w *membershipWorld) joinReq(role *entity.RoleID, members ...entity.UserID) rbac.MembershipRequirement {
	return rbac.MembershipRequirement{Op: joinOp(), Project: w.project, Members: members, Role: role}
}

func (w *membershipWorld) join(ctx context.Context, role *entity.RoleID, members ...entity.UserID) ([]entity.UserID, error) {
	return pipeline.Join(ctx, w.env, testMembership{req: w.joinReq(role, members...)})
}

func (w *membershipWorld) leave(ctx context.Context, members ...entity.UserID) ([]entity.UserID, error) {
	return pipeline.Leave(ctx, w.env, testMembership{req: rbac.MembershipRequirement{Op: leaveOp(), Project: w.project, Members: members}})
}

func TestJoin(t *testing.T) {
	tdb := newMembershipDB(t)
	t.Run("shares the project to each member capped to READ and grants the active auto_assign roles", func(t *testing.T) {
		w := tdb.world(t)
		auto := w.newRole(t, role{project: w.project, autoAssign: true, status: "ready"})
		w.newRole(t, role{project: w.project, autoAssign: false, status: "ready"})
		w.newRole(t, role{project: w.project, autoAssign: true, status: "deleted"})
		w.newRole(t, role{project: w.newProject(t), autoAssign: true, status: "ready"})
		u1, u2 := w.newMember(t), w.newMember(t)
		joined, err := w.join(ctxOf(rbac.Superadmin), nil, u1, u2)
		if err != nil {
			t.Fatal(err)
		}
		wantUsers(t, joined, u1, u2)
		w.wantShares(t, u1, u2)
		w.wantRoles(t, u1, auto)
		w.wantRoles(t, u2, auto)
		e := w.rec.entries[0]
		if e.Kind != audit.KindMembership {
			t.Fatalf("kind = %s, want membership", e.Kind)
		}
		wantTargets(t, e, u1.Runtime(), u2.Runtime())
		wantScopes(t, e, w.project.Runtime())
		for _, row := range wantLogCount(t, w.harness, 2) {
			wantMembershipRow(t, row, "join_project", "success")
			wantScopeRows(t, row, scopeText("project", w.project.UUID()))
		}
	})
	t.Run("a named role is granted beside the auto_assign roles", func(t *testing.T) {
		w := tdb.world(t)
		auto := w.newRole(t, role{project: w.project, autoAssign: true, status: "ready"})
		named := w.newRole(t, role{project: w.project, autoAssign: false, status: "ready"})
		u := w.newMember(t)
		if _, err := w.join(ctxOf(rbac.Superadmin), &named, u); err != nil {
			t.Fatal(err)
		}
		w.wantRoles(t, u, auto, named)
	})
	t.Run("a member the project already reaches is left as it stands", func(t *testing.T) {
		w := tdb.world(t)
		w.newRole(t, role{project: w.project, autoAssign: true, status: "ready"})
		named := w.newRole(t, role{project: w.project, autoAssign: false, status: "ready"})
		shared, owned, fresh := w.newMember(t), w.newMember(t), w.newMember(t)
		w.share(t, shared)
		w.own(t, owned)
		joined, err := w.join(ctxOf(rbac.Superadmin), &named, shared, owned, fresh)
		if err != nil {
			t.Fatal(err)
		}
		wantUsers(t, joined, fresh)
		w.wantShares(t, shared, fresh)
		w.wantHeld(t, shared, owned, fresh)
		w.wantRoles(t, shared)
		w.wantRoles(t, owned)
	})
	t.Run("a user the project reaches through a resource group joins", func(t *testing.T) {
		w := tdb.world(t)
		auto := w.newRole(t, role{project: w.project, autoAssign: true, status: "ready"})
		u := w.newMember(t)
		w.linkThroughGroup(t, u)
		joined, err := w.join(ctxOf(rbac.Superadmin), nil, u)
		if err != nil {
			t.Fatal(err)
		}
		wantUsers(t, joined, u)
		w.wantShares(t, u)
		w.wantRoles(t, u, auto)
		again, err := w.join(ctxOf(rbac.Superadmin), nil, u)
		if err != nil {
			t.Fatal(err)
		}
		wantUsers(t, again)
		w.wantRoles(t, u, auto)
	})
	t.Run("a project with no auto_assign role grants nothing", func(t *testing.T) {
		w := tdb.world(t)
		u := w.newMember(t)
		if _, err := w.join(ctxOf(rbac.Superadmin), nil, u); err != nil {
			t.Fatal(err)
		}
		w.wantShares(t, u)
		w.wantRoles(t, u)
	})
	t.Run("only the admitted members join", func(t *testing.T) {
		w := tdb.world(t)
		in, out := w.newMember(t), w.newMember(t)
		joined, err := pipeline.Join(ctxOf(rbac.Superadmin), w.env, testMembership{req: w.joinReq(nil, in, out), admit: []entity.UserID{in}})
		if err != nil {
			t.Fatal(err)
		}
		wantUsers(t, joined, in)
		w.wantShares(t, in)
	})
	t.Run("a member named twice joins once", func(t *testing.T) {
		w := tdb.world(t)
		u := w.newMember(t)
		joined, err := w.join(ctxOf(rbac.Superadmin), nil, u, u)
		if err != nil {
			t.Fatal(err)
		}
		wantUsers(t, joined, u)
		wantLogCount(t, w.harness, 1)
	})
	t.Run("no member passes the gate and admits nothing", func(t *testing.T) {
		w := tdb.world(t)
		joined, err := pipeline.Join(ctxOf(rbac.Superadmin), w.env, testMembership{req: w.joinReq(nil), refuse: ErrBody})
		if err != nil || joined != nil {
			t.Fatalf("got %v, %v", joined, err)
		}
		_, err = w.join(ctxOf(rbac.User), nil)
		wantCode(t, err, "user_create_forbidden")
	})
	t.Run("a role that is not an active role of the project is NotFound and writes nothing", func(t *testing.T) {
		for name, r := range map[string]role{
			"another project": {project: uuidProject(), autoAssign: false, status: "ready"},
			"deleted":         {autoAssign: false, status: "deleted"},
		} {
			t.Run(name, func(t *testing.T) {
				w := tdb.world(t)
				if r.project.IsZero() {
					r.project = w.project
				} else {
					r.project = w.newProject(t)
				}
				bad := w.newRole(t, r)
				u := w.newMember(t)
				_, err := w.join(ctxOf(rbac.Superadmin), &bad, u)
				wantCode(t, err, "role_create_not-found")
				w.wantHeld(t)
				w.wantRoles(t, u)
				wantMembershipRow(t, wantLogCount(t, w.harness, 1)[0], "join_project", "error")
			})
		}
	})
	t.Run("a project without the bit for users refuses before the store", func(t *testing.T) {
		w := tdb.world(t)
		w.grants.governed[w.project.Runtime()] = rbac.PermissionRead
		_, err := pipeline.Join(ctxOf(rbac.User), w.env, testMembership{req: w.joinReq(nil, w.newMember(t)), refuse: ErrBody})
		wantCode(t, err, "user_create_forbidden")
		w.wantHeld(t)
		wantMembershipRow(t, wantLogCount(t, w.harness, 1)[0], "join_project", "denied")
	})
	t.Run("the project bit passes a user, a monitor needs it like a user", func(t *testing.T) {
		w := tdb.world(t)
		_, err := w.join(ctxOf(rbac.Monitor), nil, w.newMember(t))
		wantCode(t, err, "user_create_forbidden")
		w.grants.governed[w.project.Runtime()] = rbac.PermissionCreate
		u := w.newMember(t)
		if _, err := w.join(ctxOf(rbac.User), nil, u); err != nil {
			t.Fatal(err)
		}
		w.wantShares(t, u)
	})
	t.Run("the refusal of the store is a failure, and its writes go with the change", func(t *testing.T) {
		w := tdb.world(t)
		refused := errcode.NewEntity("project", errcode.Create, errcode.InvalidInput)
		_, err := pipeline.Join(ctxOf(rbac.Superadmin), w.env, testMembership{req: w.joinReq(nil, w.newMember(t)), before: write("v", false), refuse: refused})
		if !errors.Is(err, refused) {
			t.Fatalf("got %v, want the refusal", err)
		}
		wantWrites(t, w.harness)
		w.wantHeld(t)
		wantMembershipRow(t, wantLogCount(t, w.harness, 1)[0], "join_project", "error")
	})
	t.Run("a failure after the store undoes the writes of the store", func(t *testing.T) {
		w := tdb.world(t)
		bad := w.newRole(t, role{project: w.project, autoAssign: false, status: "deleted"})
		_, err := pipeline.Join(ctxOf(rbac.Superadmin), w.env, testMembership{req: w.joinReq(&bad, w.newMember(t)), before: write("v", false)})
		wantCode(t, err, "role_create_not-found")
		wantWrites(t, w.harness)
	})
	t.Run("a member without a node fails", func(t *testing.T) {
		w := tdb.world(t)
		_, err := w.join(ctxOf(rbac.Superadmin), nil, entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())))
		if err == nil {
			t.Fatal("want an error")
		}
		w.wantHeld(t)
	})
	t.Run("an operation on another entity type is an input error with no entry", func(t *testing.T) {
		w := tdb.world(t)
		req := w.joinReq(nil, w.newMember(t))
		req.Op.EntityType = "project"
		_, err := pipeline.Join(ctxOf(rbac.Superadmin), w.env, testMembership{req: req})
		wantCode(t, err, "project_create_bad-request")
		wantLogCount(t, w.harness, 0)
	})
	t.Run("a join records the permission position, a join of reached members does not", func(t *testing.T) {
		w := tdb.world(t)
		actor := w.newUser(t, "alice")
		u := w.newMember(t)
		_, before := w.positions(t, actor)
		if _, err := w.join(ctxOfUser(rbac.Superadmin, actor), nil, u); err != nil {
			t.Fatal(err)
		}
		_, after := w.positions(t, actor)
		if after == before {
			t.Fatalf("permission position stayed at %s", after)
		}
		if _, err := w.join(ctxOfUser(rbac.Superadmin, actor), nil, u); err != nil {
			t.Fatal(err)
		}
		if _, again := w.positions(t, actor); again != after {
			t.Fatalf("permission position moved from %s to %s without a change", after, again)
		}
	})
}

func uuidProject() entity.ProjectID { return entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())) }

func TestLeave(t *testing.T) {
	tdb := newMembershipDB(t)
	t.Run("the project stops holding each member and every role of the project is taken back", func(t *testing.T) {
		w := tdb.world(t)
		auto := w.newRole(t, role{project: w.project, autoAssign: true, status: "ready"})
		inactive := w.newRole(t, role{project: w.project, autoAssign: false, status: "deleted"})
		elsewhere := w.newRole(t, role{project: w.newProject(t), autoAssign: false, status: "ready"})
		shared, owned, stays, outsider := w.newMember(t), w.newMember(t), w.newMember(t), w.newMember(t)
		w.share(t, shared)
		w.own(t, owned)
		w.share(t, stays)
		w.grant(t, shared, auto)
		w.grant(t, shared, inactive)
		w.grant(t, shared, elsewhere)
		w.grant(t, stays, auto)
		w.grant(t, outsider, auto)
		left, err := w.leave(ctxOf(rbac.Superadmin), shared, owned, outsider, shared)
		if err != nil {
			t.Fatal(err)
		}
		wantUsers(t, left, shared, owned)
		w.wantHeld(t, stays)
		w.wantRoles(t, shared, elsewhere)
		w.wantRoles(t, stays, auto)
		w.wantRoles(t, outsider)
		for _, row := range wantLogCount(t, w.harness, 3) {
			wantMembershipRow(t, row, "leave_project", "success")
		}
	})
	t.Run("a user reached through a resource group did not leave, and loses the roles", func(t *testing.T) {
		w := tdb.world(t)
		r := w.newRole(t, role{project: w.project, autoAssign: false, status: "ready"})
		u := w.newMember(t)
		w.linkThroughGroup(t, u)
		w.grant(t, u, r)
		left, err := w.leave(ctxOf(rbac.Superadmin), u)
		if err != nil {
			t.Fatal(err)
		}
		wantUsers(t, left)
		w.wantRoles(t, u)
	})
	t.Run("a leave that only takes roles back records the permission position", func(t *testing.T) {
		w := tdb.world(t)
		actor := w.newUser(t, "bob")
		r := w.newRole(t, role{project: w.project, autoAssign: true, status: "ready"})
		u := w.newMember(t)
		w.grant(t, u, r)
		_, before := w.positions(t, actor)
		left, err := w.leave(ctxOfUser(rbac.Superadmin, actor), u)
		if err != nil {
			t.Fatal(err)
		}
		wantUsers(t, left)
		w.wantRoles(t, u)
		if _, after := w.positions(t, actor); after == before {
			t.Fatalf("permission position stayed at %s", after)
		}
	})
	t.Run("the refusal of the store runs with no member", func(t *testing.T) {
		w := tdb.world(t)
		_, err := pipeline.Leave(ctxOf(rbac.Superadmin), w.env, testMembership{req: rbac.MembershipRequirement{Op: leaveOp(), Project: w.project}, refuse: ErrBody})
		if !errors.Is(err, ErrBody) {
			t.Fatalf("got %v, want the refusal", err)
		}
	})
	t.Run("a project without the bit for users refuses", func(t *testing.T) {
		w := tdb.world(t)
		u := w.newMember(t)
		w.share(t, u)
		w.grants.governed[w.project.Runtime()] = rbac.PermissionCreate
		_, err := w.leave(ctxOf(rbac.User), u)
		wantCode(t, err, "user_purge_forbidden")
		w.wantShares(t, u)
		wantMembershipRow(t, wantLogCount(t, w.harness, 1)[0], "leave_project", "denied")
	})
	t.Run("a role on a leave is an input error with no entry", func(t *testing.T) {
		w := tdb.world(t)
		r := w.newRole(t, role{project: w.project, autoAssign: false, status: "ready"})
		_, err := pipeline.Leave(ctxOf(rbac.Superadmin), w.env, testMembership{
			req: rbac.MembershipRequirement{Op: leaveOp(), Project: w.project, Members: []entity.UserID{w.newMember(t)}, Role: &r},
		})
		wantCode(t, err, "user_purge_bad-request")
		wantLogCount(t, w.harness, 0)
	})
}
