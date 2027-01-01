package pipeline_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// rosterRole inserts a ready role scoped to scope and returns its id.
func (w *membershipWorld) rosterRole(t *testing.T, scope entity.RuntimeID, autoAssign bool, preset *uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := w.pool.QueryRow(t.Context(),
		`INSERT INTO roles (name, source, state, auto_assign, role_preset_id, scope_type, scope_id)
		 VALUES ($1, 'custom', 'ready', $2, $3, $4, $5) RETURNING id`,
		"r-"+uuid.Must(uuid.NewV7()).String(), autoAssign, preset, string(scope.Type), scope.UUID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// rosterHeld returns the roles the user holds, sorted.
func (w *membershipWorld) rosterHeld(t *testing.T, u entity.UserID) []uuid.UUID {
	t.Helper()
	rows, err := w.pool.Query(t.Context(), `SELECT role_id FROM role_user_relations WHERE user_id = $1 ORDER BY role_id`, u.UUID())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func (w *membershipWorld) rosterDomain(t *testing.T) entity.RuntimeID {
	t.Helper()
	d := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	w.inTx(t, func(tx pgx.Tx) error { return graph.New().ProvisionGlobal(t.Context(), tx, d) })
	return d
}

func TestRosterEnrollSharesReadAndGrantsScopeRoles(t *testing.T) {
	w := newMembershipWorld(t)
	member, owner := w.newMember(t), w.newMember(t)
	scope := w.project.Runtime()
	auto := w.rosterRole(t, scope, true, nil)
	w.rosterRole(t, scope, false, nil)
	var preset uuid.UUID
	err := w.pool.QueryRow(t.Context(),
		`INSERT INTO role_presets (name, role_name_template, scope_type, auto_assign_to_owner) VALUES ($1, 'owner', 'project', true) RETURNING id`,
		"p-"+uuid.Must(uuid.NewV7()).String()).Scan(&preset)
	if err != nil {
		t.Fatal(err)
	}
	ownerRole := w.rosterRole(t, scope, false, &preset)
	roster := pipeline.NewRoster(graph.New())

	w.inTx(t, func(tx pgx.Tx) error {
		return roster.Enroll(t.Context(), tx, graph.Link{Scope: scope, Entity: member.Runtime()}, false)
	})
	w.inTx(t, func(tx pgx.Tx) error {
		return roster.Enroll(t.Context(), tx, graph.Link{Scope: scope, Entity: owner.Runtime()}, true)
	})

	w.wantShares(t, member, owner)
	w.wantRoles(t, member, entity.NewID[entity.RoleKind](auto))
	w.wantRoles(t, owner, entity.NewID[entity.RoleKind](auto), entity.NewID[entity.RoleKind](ownerRole))
}

func TestRosterEnrollLeavesAUserTheScopeReachesAlready(t *testing.T) {
	w := newMembershipWorld(t)
	own, shared := w.newMember(t), w.newMember(t)
	w.own(t, own)
	w.share(t, shared)
	w.rosterRole(t, w.project.Runtime(), true, nil)
	roster := pipeline.NewRoster(graph.New())

	for _, u := range []entity.UserID{own, shared} {
		w.inTx(t, func(tx pgx.Tx) error {
			return roster.Enroll(t.Context(), tx, graph.Link{Scope: w.project.Runtime(), Entity: u.Runtime()}, true)
		})
	}

	w.wantShares(t, shared)
	w.wantHeld(t, own, shared)
	if got := w.rosterHeld(t, own); len(got) != 0 {
		t.Errorf("roles of the owning user = %v, want none: it was left as it is", got)
	}
	if got := w.rosterHeld(t, shared); len(got) != 0 {
		t.Errorf("roles of the sharing user = %v, want none: it was left as it is", got)
	}
}

func TestRosterEnrollPutsAUserAResourceGroupReachesOnTheProject(t *testing.T) {
	w := newMembershipWorld(t)
	user := w.newMember(t)
	w.linkThroughGroup(t, user)
	auto := w.rosterRole(t, w.project.Runtime(), true, nil)
	roster := pipeline.NewRoster(graph.New())

	w.inTx(t, func(tx pgx.Tx) error {
		return roster.Enroll(t.Context(), tx, graph.Link{Scope: w.project.Runtime(), Entity: user.Runtime()}, false)
	})

	w.wantShares(t, user)
	w.wantRoles(t, user, entity.NewID[entity.RoleKind](auto))
}

func TestRosterMoveUserChangesScopesAndRoles(t *testing.T) {
	w := newMembershipWorld(t)
	user := w.newMember(t)
	from, to, kept := w.rosterDomain(t), w.rosterDomain(t), w.rosterDomain(t)
	w.inTx(t, func(tx pgx.Tx) error {
		return graph.New().CreatedIn(t.Context(), tx, user.Runtime(), []entity.RuntimeID{from, kept})
	})
	oldRole, keptRole := w.rosterRole(t, from, true, nil), w.rosterRole(t, kept, true, nil)
	newRole := w.rosterRole(t, to, true, nil)
	w.rosterRole(t, to, false, nil)
	for _, r := range []uuid.UUID{oldRole, keptRole} {
		w.grant(t, user, entity.NewID[entity.RoleKind](r))
	}
	roster := pipeline.NewRoster(graph.New())

	w.inTx(t, func(tx pgx.Tx) error {
		return roster.MoveUser(t.Context(), tx, user.Runtime(), graph.Move{From: []entity.RuntimeID{from, kept}, To: []entity.RuntimeID{to, kept}})
	})

	owners := w.rosterOwners(t, user)
	want := []uuid.UUID{to.UUID, kept.UUID}
	sortRosterUUIDs(want)
	if !slices.Equal(owners, want) {
		t.Errorf("domains that own the user = %v, want %v", owners, want)
	}
	wantRoles := []uuid.UUID{newRole, keptRole}
	sortRosterUUIDs(wantRoles)
	if got := w.rosterHeld(t, user); !slices.Equal(got, wantRoles) {
		t.Errorf("roles after the move = %v, want the new domain's auto_assign role and the kept one %v", got, wantRoles)
	}
}

func sortRosterUUIDs(ids []uuid.UUID) {
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
}

// rosterOwners returns the domains that own the user, sorted.
func (w *membershipWorld) rosterOwners(t *testing.T, u entity.UserID) []uuid.UUID {
	t.Helper()
	rows, err := w.pool.Query(t.Context(), `SELECT s.entity_id FROM entity_memberships em
		JOIN virtual_entities s ON s.id = em.virtual_entity_id
		JOIN virtual_entities m ON m.id = em.member_entity_id
		WHERE m.entity_id = $1 AND s.entity_type = 'domain' ORDER BY s.entity_id`, u.UUID())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRosterEnrollSkipsAUserAProjectOfTheScopeHolds(t *testing.T) {
	w := newMembershipWorld(t)
	member := w.newMember(t)
	w.share(t, member)
	domain := w.rosterDomain(t)
	w.inTx(t, func(tx pgx.Tx) error {
		return graph.New().Govern(t.Context(), tx, graph.Link{Scope: domain, Entity: w.project.Runtime()}, rbac.PermissionRead)
	})
	w.rosterRole(t, domain, true, nil)
	roster := pipeline.NewRoster(graph.New())

	w.inTx(t, func(tx pgx.Tx) error {
		return roster.Enroll(t.Context(), tx, graph.Link{Scope: domain, Entity: member.Runtime()}, false)
	})

	if got := w.rosterHeld(t, member); len(got) != 0 {
		t.Errorf("roles = %v, want none: the domain reaches the user through its project", got)
	}
}

func TestRosterEnrollRejectsAnEntityThatIsNotAUser(t *testing.T) {
	w := newMembershipWorld(t)
	roster := pipeline.NewRoster(graph.New())
	err := dbtest.InTx(t, w.pool, func(tx pgx.Tx) error {
		return roster.Enroll(t.Context(), tx, graph.Link{Scope: w.rosterDomain(t), Entity: w.newProject(t).Runtime()}, false)
	})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Fatalf("Enroll of a project = %v, want InvalidInput", err)
	}
}

func TestRosterGrantScopeRolesGivesTheAutoAssignRolesWithNoShare(t *testing.T) {
	w := newMembershipWorld(t)
	user := w.newMember(t)
	domain := w.rosterDomain(t)
	auto := w.rosterRole(t, domain, true, nil)
	w.rosterRole(t, domain, false, nil)
	roster := pipeline.NewRoster(graph.New())

	for range 2 {
		w.inTx(t, func(tx pgx.Tx) error { return roster.GrantScopeRoles(t.Context(), tx, domain, user) })
	}

	if got := w.rosterHeld(t, user); !slices.Equal(got, []uuid.UUID{auto}) {
		t.Errorf("roles = %v, want only the auto_assign role %v", got, auto)
	}
	if got := w.rosterOwners(t, user); len(got) != 0 {
		t.Errorf("domains that own the user = %v, want none", got)
	}
}

func TestRosterMoveUserTwiceChangesNothingTheSecondTime(t *testing.T) {
	w := newMembershipWorld(t)
	user := w.newMember(t)
	from, to := w.rosterDomain(t), w.rosterDomain(t)
	w.inTx(t, func(tx pgx.Tx) error {
		return graph.New().CreatedIn(t.Context(), tx, user.Runtime(), []entity.RuntimeID{from})
	})
	newRole := w.rosterRole(t, to, true, nil)
	roster := pipeline.NewRoster(graph.New())

	for range 2 {
		w.inTx(t, func(tx pgx.Tx) error {
			return roster.MoveUser(t.Context(), tx, user.Runtime(), graph.Move{From: []entity.RuntimeID{from}, To: []entity.RuntimeID{to}})
		})
	}

	if got := w.rosterOwners(t, user); !slices.Equal(got, []uuid.UUID{to.UUID}) {
		t.Errorf("domains that own the user = %v, want %v", got, to.UUID)
	}
	if got := w.rosterHeld(t, user); !slices.Equal(got, []uuid.UUID{newRole}) {
		t.Errorf("roles = %v, want %v", got, newRole)
	}
}

func TestRosterWithdrawTakesTheMembershipAndEveryRoleOfTheScopeBack(t *testing.T) {
	w := newMembershipWorld(t)
	member, bystander := w.newMember(t), w.newMember(t)
	scope := w.project.Runtime()
	auto := w.rosterRole(t, scope, true, nil)
	plain := w.rosterRole(t, scope, false, nil)
	elsewhere := w.rosterRole(t, w.newProject(t).Runtime(), true, nil)
	roster := pipeline.NewRoster(graph.New())
	for _, u := range []entity.UserID{member, bystander} {
		w.inTx(t, func(tx pgx.Tx) error {
			return roster.Enroll(t.Context(), tx, graph.Link{Scope: scope, Entity: u.Runtime()}, false)
		})
	}
	w.grant(t, member, entity.NewID[entity.RoleKind](plain))
	w.grant(t, member, entity.NewID[entity.RoleKind](elsewhere))

	w.inTx(t, func(tx pgx.Tx) error {
		return roster.Withdraw(t.Context(), tx, graph.Link{Scope: scope, Entity: member.Runtime()})
	})

	w.wantShares(t, bystander)
	w.wantRoles(t, member, entity.NewID[entity.RoleKind](elsewhere))
	w.wantRoles(t, bystander, entity.NewID[entity.RoleKind](auto))
}
