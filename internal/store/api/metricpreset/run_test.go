package metricpresetstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func (e *env) preset(t *testing.T, target *metricpreset.TargetType) metricpreset.MetricPreset {
	t.Helper()
	in := template()
	in.TargetType = target
	v, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func ptrTo[T any](v T) *T { return &v }

// scopeNode puts an entity of another kind in the graph as a scope: its node, which owns and
// governs itself.
func (e *env) scopeNode(t *testing.T, kind entity.Type) entity.RuntimeID {
	t.Helper()
	id := entity.RuntimeID{Type: kind, UUID: uuid.Must(uuid.NewV7())}
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.New().ProvisionGlobal(t.Context(), tx, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return id
}

// govern makes the project govern the entity, as a link of a resource group to a project does.
func (e *env) govern(t *testing.T, project, target entity.RuntimeID) {
	t.Helper()
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.New().Govern(t.Context(), tx, graph.Link{Scope: project, Entity: target}, rbac.PermissionFull()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// holder is a user with a role in the scope that reads the given entity types.
func (e *env) holder(t *testing.T, scope entity.RuntimeID, types ...entity.Type) context.Context {
	t.Helper()
	ctx, user := userCtxWithID(rbac.User)
	if _, err := e.pool.Exec(t.Context(), `ALTER TABLE role_user_relations DROP CONSTRAINT IF EXISTS fk_role_user_relations_user_id_users`); err != nil {
		t.Fatal(err)
	}
	var role uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`, "holder-"+scope.UUID.String(), string(scope.Type), scope.UUID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	for _, typ := range types {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
			role, string(typ), int16(rbac.PermissionRead)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
	return ctx
}

func wantRefused(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("err = %v, want Forbidden", err)
	}
}

func TestPresetIsReadWithNoDecision(t *testing.T) {
	e := newEnv(t)
	created := e.preset(t, ptrTo(metricpreset.TargetSession))
	// A user with no role still gets the preset: the decision is the Authorize of the run.
	got, err := e.store.Preset(e.user, created.ID)
	if err != nil || got.ID != created.ID || got.TargetType == nil || *got.TargetType != metricpreset.TargetSession {
		t.Fatalf("Preset = %+v, %v", got, err)
	}
	missing := entity.NewID[entity.MetricPresetKind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.Preset(e.user, missing); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Preset of a missing id = %v, want NotFound", err)
	}
}

// A user that reads the session metrics of a project reads that project, and no other.
func TestAuthorizeASessionPresetInAProject(t *testing.T) {
	e := newEnv(t)
	p := e.preset(t, ptrTo(metricpreset.TargetSession))
	project, other := e.scopeNode(t, "project"), e.scopeNode(t, "project")
	member := e.holder(t, project, metricpreset.SessionMetricType)
	access := func(scope entity.RuntimeID) metricpreset.Access {
		a, err := p.ScopedAccess(metricpreset.Scope{Kind: metricpreset.ScopeProject, ID: scope.UUID})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	if err := e.store.Authorize(member, p, access(project)); err != nil {
		t.Fatalf("the project of the role = %v", err)
	}
	wantRefused(t, e.store.Authorize(member, p, access(other)))
	wantRefused(t, e.store.Authorize(e.user, p, access(project)))
	if err := e.store.Authorize(e.admin, p, access(other)); err != nil {
		t.Fatalf("a superadmin = %v", err)
	}
	// The READ of the project itself is not the READ of its session metrics.
	readsProject := e.holder(t, project, entity.ProjectKind{}.Type())
	wantRefused(t, e.store.Authorize(readsProject, p, access(project)))
}

// The role of a project applies in the resource group the project is linked to: the node metrics
// of the group are read, and the sessions of the group, which are the sessions of other projects
// too, are not.
func TestAuthorizeAProjectAdminInALinkedResourceGroup(t *testing.T) {
	e := newEnv(t)
	sessions := e.preset(t, ptrTo(metricpreset.TargetSession))
	nodes := e.preset(t, ptrTo(metricpreset.TargetAgent))
	project, group := e.scopeNode(t, "project"), e.scopeNode(t, "resource_group")
	e.govern(t, project, group)
	admin := e.holder(t, project, metricpreset.SessionMetricType, metricpreset.AgentMetricType)
	scope := metricpreset.Scope{Kind: metricpreset.ScopeResourceGroup, ID: group.UUID}

	sa, err := sessions.ScopedAccess(scope)
	if err != nil {
		t.Fatal(err)
	}
	wantRefused(t, e.store.Authorize(admin, sessions, sa))
	na, err := nodes.ScopedAccess(scope)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.Authorize(admin, nodes, na); err != nil {
		t.Fatalf("the node metrics of the linked resource group = %v", err)
	}
	unlinked := metricpreset.Scope{Kind: metricpreset.ScopeResourceGroup, ID: e.scopeNode(t, "resource_group").UUID}
	ua, err := nodes.ScopedAccess(unlinked)
	if err != nil {
		t.Fatal(err)
	}
	wantRefused(t, e.store.Authorize(admin, nodes, ua))
}

// A run over the whole system is for the global READ: a superadmin and a monitor pass, and a
// project admin does not.
func TestAuthorizeTheRunOverTheWholeSystem(t *testing.T) {
	e := newEnv(t)
	project := e.scopeNode(t, "project")
	admin := e.holder(t, project, metricpreset.SessionMetricType, metricpreset.AgentMetricType)
	monitor := userCtx(rbac.Monitor)
	for name, p := range map[string]metricpreset.MetricPreset{
		"session": e.preset(t, ptrTo(metricpreset.TargetSession)),
		"agent":   e.preset(t, ptrTo(metricpreset.TargetAgent)),
		"none":    e.preset(t, nil),
	} {
		a := p.GlobalAccess()
		if err := e.store.Authorize(e.admin, p, a); err != nil {
			t.Errorf("%s: a superadmin = %v", name, err)
		}
		if err := e.store.Authorize(monitor, p, a); err != nil {
			t.Errorf("%s: a monitor = %v", name, err)
		}
		if err := e.store.Authorize(admin, p, a); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("%s: a project admin = %v, want Forbidden", name, err)
		}
	}
}

// The target type chose the requirement; a preset that changed it before the decision is a
// conflict, not a run with the other requirement.
func TestAuthorizeRefusesAPresetWhoseTargetTypeChanged(t *testing.T) {
	e := newEnv(t)
	p := e.preset(t, ptrTo(metricpreset.TargetSession))
	if _, err := e.store.Update(e.admin, p.ID, metricpreset.UpdateInput{TargetType: patch.Set(metricpreset.TargetAgent)}); err != nil {
		t.Fatal(err)
	}
	a := p.GlobalAccess()
	if err := e.store.Authorize(e.admin, p, a); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("Authorize of a stale preset = %v, want Conflict", err)
	}
}

func TestAuthorizePreviewIsTheGlobalCreate(t *testing.T) {
	e := newEnv(t)
	if err := e.store.AuthorizePreview(e.admin); err != nil {
		t.Fatalf("a superadmin = %v", err)
	}
	wantRefused(t, e.store.AuthorizePreview(e.user))
	// The READ of the presets is not the CREATE.
	wantRefused(t, e.store.AuthorizePreview(e.reader))
	// A monitor reads and does not create.
	wantRefused(t, e.store.AuthorizePreview(userCtx(rbac.Monitor)))
}
