package rbacstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/entitylabel"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	entitylabelstore "github.com/lablup/backend.ai/internal/store/api/entitylabel"
	entitysharestore "github.com/lablup/backend.ai/internal/store/api/entityshare"
	historystore "github.com/lablup/backend.ai/internal/store/api/history"
	metricpresetstore "github.com/lablup/backend.ai/internal/store/api/metricpreset"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// The stores of this file name a deployment as deployment; the gate decides an owned one as its
// model deployment.

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// ownedWorld is a project with its users and deployments.
type ownedWorld struct {
	*graphFixture
	gate           *rbacstore.Gate
	pools          *db.Pools
	domain, group  uuid.UUID
	project, owner uuid.UUID
}

func newOwnedWorld(t *testing.T) *ownedWorld {
	t.Helper()
	pool := newReaderPool(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	w := &ownedWorld{graphFixture: newFixture(t, pool), gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), pools: db.NewPools(pool, nil, nil, "")}
	w.domain = w.one(`INSERT INTO domains (name, state) VALUES ('owned-d', 'ready') RETURNING id`)
	w.exec(`INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('owned-pp', 0, 0, 0)`)
	profile := w.one(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('owned-sp', 'fifo', '{}') RETURNING id`)
	w.group = w.one(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('owned-rg', $1) RETURNING id`, profile)
	w.owner = w.newUser("owned-owner")
	w.project = w.one(`INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id, state)
		VALUES ('owned-p', '{}', '{}', 'owned-pp', 'general', $1, 'ready') RETURNING id`, w.domain)
	w.provisionIn(entity.RuntimeID{Type: typeProject, UUID: w.project})
	return w
}

func (w *ownedWorld) newUser(name string) uuid.UUID {
	w.t.Helper()
	w.exec(`INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1, 0, 0, 0, 0)`, name)
	return w.one(`WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, name, w.domain)
}

func (w *ownedWorld) provisionIn(id entity.RuntimeID, scopes ...entity.RuntimeID) {
	w.t.Helper()
	err := pgx.BeginFunc(w.t.Context(), w.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(w.t.Context(), tx, id, scopes)
	})
	if err != nil {
		w.t.Fatal(err)
	}
}

// deployment adds a deployment of the project.
func (w *ownedWorld) deployment(name string) entity.RuntimeID {
	w.t.Helper()
	id := w.one(`INSERT INTO deployments (name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at,
		replica_count, open_to_public, updated_at)
		VALUES ($1, $2, $3, $4, $5, 'ready', 'ready', now(), 1, false, now()) RETURNING id`, name, w.domain, w.project, w.group, w.owner)
	node := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: id}
	w.provisionIn(node, entity.RuntimeID{Type: typeProject, UUID: w.project})
	return node
}

// ownByModel makes a model deployment own the deployment.
func (w *ownedWorld) ownByModel(d entity.RuntimeID) {
	w.t.Helper()
	w.exec(`INSERT INTO model_deployments (id) VALUES ($1)`, d.UUID)
	w.provisionIn(entity.RuntimeID{Type: modeldeployment.Kind{}.Type(), UUID: d.UUID}, entity.RuntimeID{Type: typeProject, UUID: w.project})
}

// ownedRole is the bits on a type that a role of a scope holds; with no bits there is no role.
type ownedRole struct {
	scope   entity.RuntimeID
	subject entity.Type
	bits    []rbac.Permission
}

// actorWith is the context of the user with the system role and the role of r.
func (w *ownedWorld) actorWith(user uuid.UUID, role rbac.SystemRole, r ownedRole) context.Context {
	w.t.Helper()
	w.user = entity.NewID[entity.UserKind](user)
	if len(r.bits) > 0 {
		w.grant(r.scope, "ready", r.subject, r.bits...)
	}
	ctx := requestctx.WithRequestID(context.Background(), "request-owned")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return withUser(ctx, w.actorUser(role))
}

func wantOwnedKind(t *testing.T, err error, kind errcode.Kind) {
	t.Helper()
	var ec *errcode.Error
	if !errors.As(err, &ec) || ec.Kind != kind {
		t.Fatalf("err = %v, want kind %s", err, kind)
	}
}

func TestLabelHistoryAndMetricRunFollowTheOwner(t *testing.T) {
	w := newOwnedWorld(t)
	owned := w.deployment("owned")
	w.ownByModel(owned)
	labels, err := entitylabelstore.New(entitylabelstore.Deps{Pools: w.pools, Gate: w.gate, Audit: dropAudit{}, Positions: writepos.New()})
	if err != nil {
		t.Fatal(err)
	}
	histories, err := historystore.New(historystore.Deps{Pools: w.pools, Gate: w.gate, Positions: writepos.New()})
	if err != nil {
		t.Fatal(err)
	}
	presets, err := metricpresetstore.New(metricpresetstore.Deps{Pools: w.pools, Gate: w.gate, Audit: dropAudit{}, Graph: graph.New(), Positions: writepos.New()})
	if err != nil {
		t.Fatal(err)
	}
	project := entity.RuntimeID{Type: typeProject, UUID: w.project}
	admin := w.actorWith(w.owner, rbac.Superadmin, ownedRole{})
	target := metricpreset.TargetSession
	preset, err := presets.Create(admin, metricpreset.CreateInput{
		Name: "owned-cpu", MetricName: "backendai_container_utilization",
		QueryTemplate: `sum(backendai_container_utilization{${{labels}}})`, TargetType: &target,
	})
	if err != nil {
		t.Fatal(err)
	}
	access, err := preset.ScopedAccess(metricpreset.Scope{Kind: metricpreset.ScopeDeployment, ID: owned.UUID})
	if err != nil {
		t.Fatal(err)
	}
	calls := map[string]func(context.Context) error{
		"label": func(ctx context.Context) error {
			_, err := labels.Set(ctx, entitylabel.SetInput{Target: owned, Key: "tier", Value: "gold"})
			return err
		},
		"history": func(ctx context.Context) error {
			_, err := histories.ScopedSearch(ctx, []history.Target{{Type: owned.Type, ID: owned.UUID}}, history.SearchInput{})
			return err
		},
		"metric run": func(ctx context.Context) error { return presets.Authorize(ctx, preset, access) },
	}
	generic := w.actorWith(w.newUser("owned-generic"), rbac.User, ownedRole{project, entity.DeploymentKind{}.Type(), []rbac.Permission{read, update}})
	model := w.actorWith(w.newUser("owned-model"), rbac.User, ownedRole{project, modeldeployment.Kind{}.Type(), []rbac.Permission{read, update}})
	for name, call := range calls {
		// The history search does not tell a refused target from a missing one.
		refused := errcode.Forbidden
		if name == "history" {
			refused = errcode.InvalidInput
		}
		t.Run(name, func(t *testing.T) {
			wantOwnedKind(t, call(generic), refused)
			if err := call(model); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestShareOfAnOwnedDeploymentIsRejected(t *testing.T) {
	w := newOwnedWorld(t)
	shares, err := entitysharestore.New(entitysharestore.Deps{
		Pools: w.pools, Gate: w.gate, Audit: dropAudit{}, Graph: graph.New(), Positions: writepos.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	generic, owned, late := w.deployment("generic"), w.deployment("owned"), w.deployment("late")
	w.ownByModel(owned)
	recipient := entity.NewID[entity.UserKind](w.newUser("owned-recipient"))
	w.provisionIn(recipient.Runtime())
	personal := w.one(`INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id, creator_id, state)
		VALUES ('owned-personal', '{}', '{}', 'owned-pp', 'personal', $1, $2, 'ready') RETURNING id`, w.domain, recipient.UUID())
	w.provisionIn(entity.RuntimeID{Type: typeProject, UUID: personal})
	admin := w.actorWith(w.owner, rbac.Superadmin, ownedRole{})
	user := w.actorWith(recipient.UUID(), rbac.User, ownedRole{recipient.Runtime(), entityshare.Type(), []rbac.Permission{update}})
	offer := func(target entity.RuntimeID) (entityshare.EntityShare, error) {
		return shares.Create(admin, entityshare.CreateInput{Target: target, Recipient: entityshare.Recipient{User: &recipient}})
	}

	// The offer of a generic deployment is made and accepted as before.
	share, err := offer(generic)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := shares.Accept(user, share.ID); err != nil || got.Status != entityshare.StatusAccepted {
		t.Fatalf("Accept = %+v, %v", got, err)
	}

	_, err = offer(owned)
	wantOwnedKind(t, err, errcode.InvalidInput)

	// An offer made before a model deployment owned the deployment is not accepted.
	early, err := offer(late)
	if err != nil {
		t.Fatal(err)
	}
	w.ownByModel(late)
	_, err = shares.Accept(user, early.ID)
	wantOwnedKind(t, err, errcode.InvalidInput)
}
