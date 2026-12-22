package deploymentstore_test

import (
	"context"
	"net/netip"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/entitylabel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	entitylabelstore "github.com/lablup/backend.ai/internal/store/api/entitylabel"
	historystore "github.com/lablup/backend.ai/internal/store/api/history"
	metricpresetstore "github.com/lablup/backend.ai/internal/store/api/metricpreset"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// globalReader is a user that holds the global READ of the types.
func (e *env) globalReader(t *testing.T, types ...entity.Type) context.Context {
	t.Helper()
	global := e.scan(t, `SELECT id FROM global_entities WHERE name = 'global'`)
	grants := []roleGrant{}
	for _, typ := range types {
		grants = append(grants, roleGrant{ScopeType: rbacstore.GlobalType, ScopeID: global, On: typ, Perm: rbac.PermissionRead})
	}
	return e.userWithRole(t, e.newUser(t), grants...)
}

func monitor(userID uuid.UUID) context.Context {
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](userID), Role: rbac.Monitor}
	ctx := requestctx.WithRequestID(context.Background(), "request-monitor")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// children adds a revision and a replica to the deployment.
func (e *env) children(t *testing.T, id entity.DeploymentID) {
	t.Helper()
	revision := e.revision(t, id, 1)
	group := e.replicaGroup(t, id, revision)
	e.exec(t, `INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic)
		VALUES ($1, $2, $3, 'running', now(), 'active')`, id.UUID(), group, revision)
}

func TestGlobalReadsAreSplitByTheOwner(t *testing.T) {
	e := newEnv(t)
	s := e.ownedSetup(t)
	e.children(t, s.generic)
	e.children(t, s.owned)
	cases := []struct {
		name string
		ctx  context.Context
		want []entity.DeploymentID
	}{
		{"deployment", e.globalReader(t, deployment.Type()), []entity.DeploymentID{s.generic}},
		{"model deployment", e.globalReader(t, modeldeployment.Kind{}.Type()), []entity.DeploymentID{s.owned}},
		{"both", e.globalReader(t, deployment.Type(), modeldeployment.Kind{}.Type()), []entity.DeploymentID{s.generic, s.owned}},
		{"superadmin", e.admin, []entity.DeploymentID{s.generic, s.owned}},
		{"monitor", monitor(e.newUser(t)), []entity.DeploymentID{s.generic, s.owned}},
	}
	sorted := func(ids []entity.DeploymentID) []string {
		out := make([]string, len(ids))
		for i, id := range ids {
			out[i] = id.String()
		}
		slices.Sort(out)
		return out
	}
	for _, c := range cases {
		want := sorted(c.want)
		found, err := e.store.GlobalSearch(c.ctx, deployment.SearchInput{})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		agg, err := e.store.GlobalAggregate(c.ctx, deployment.AggregateInput{})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		replicas, err := e.store.AdminSearchReplicas(c.ctx, deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]{})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		revisions, err := e.store.AdminSearchRevisions(c.ctx, deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]{})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var ofSearch, ofReplica, ofRevision []entity.DeploymentID
		for _, d := range found.Items {
			ofSearch = append(ofSearch, d.ID)
		}
		for _, r := range replicas.Items {
			ofReplica = append(ofReplica, r.DeploymentID)
		}
		for _, r := range revisions.Items {
			ofRevision = append(ofRevision, r.DeploymentID)
		}
		for what, got := range map[string][]entity.DeploymentID{"search": ofSearch, "replicas": ofReplica, "revisions": ofRevision} {
			if !slices.Equal(sorted(got), want) {
				t.Errorf("%s: %s = %v, want %v", c.name, what, sorted(got), want)
			}
		}
		if agg.Total.Count != len(want) || found.Total != len(want) || replicas.Total != len(want) || revisions.Total != len(want) {
			t.Errorf("%s: counts = %d, %d, %d, %d, want %d", c.name, agg.Total.Count, found.Total, replicas.Total, revisions.Total, len(want))
		}
	}
}

func TestForceTerminateOfAnOwnedDeploymentNeedsTheModelDeployment(t *testing.T) {
	e := newEnv(t)
	s := e.ownedSetup(t)
	_, err := e.store.Terminate(e.projectUser(t, deployment.Type()), s.owned, deployment.TerminateInput{Force: true})
	wantKind(t, err, errcode.Forbidden)
	if _, err := e.store.Terminate(e.projectUser(t, modeldeployment.Kind{}.Type()), s.owned, deployment.TerminateInput{Force: true}); err != nil {
		t.Fatal(err)
	}
}

func TestBulkOfMixedIDsDecidesEachByItsOwner(t *testing.T) {
	e := newEnv(t)
	s := e.ownedSetup(t)
	user := e.projectUser(t, deployment.Type())
	ids := []entity.DeploymentID{s.generic, s.owned}

	got, err := e.store.BulkGet(user, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Successes) != 1 || got.Successes[0].ID != s.generic || len(got.Failed) != 1 || got.Failed[0].ID != s.owned {
		t.Fatalf("bulk get = %+v", got)
	}
	stopped, err := e.store.PartialBulkTerminate(user, deployment.BulkTerminateInput{IDs: ids})
	if err != nil {
		t.Fatal(err)
	}
	if len(stopped.Successes) != 1 || stopped.Successes[0].ID != s.generic || len(stopped.Failed) != 1 || stopped.Failed[0].ID != s.owned {
		t.Fatalf("bulk terminate = %+v", stopped)
	}
}

func TestShareOfTheModelDeploymentGrantsWithinItsCap(t *testing.T) {
	e := newEnv(t)
	s := e.ownedSetup(t)
	userID := e.newUser(t)
	own := entity.NewID[entity.UserKind](userID).Runtime()
	e.provision(t, own)
	grants := []roleGrant{}
	for _, p := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate} {
		grants = append(grants, roleGrant{ScopeType: own.Type, ScopeID: userID, On: modeldeployment.Kind{}.Type(), Perm: p})
	}
	user := e.userWithRole(t, userID, grants...)
	_, err := e.store.Get(user, s.owned)
	wantKind(t, err, errcode.Forbidden)

	membership := e.scan(t, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
		SELECT sc.id, m.id, true FROM virtual_entities AS sc, virtual_entities AS m
		WHERE sc.entity_type = 'user' AND sc.entity_id = $1 AND m.entity_type = 'model_deployment' AND m.entity_id = $2
		RETURNING id`, userID, s.owned.UUID())
	e.exec(t, `INSERT INTO entity_membership_caps (membership_id, permission, all_fields) VALUES ($1, $2, true)`, membership, int16(rbac.PermissionRead))

	if _, err := e.store.Get(user, s.owned); err != nil {
		t.Fatal(err)
	}
	_, err = e.store.Update(user, s.owned, deployment.UpdateInput{Name: patch.Set("renamed")})
	wantKind(t, err, errcode.Forbidden)
}

func TestOwnedDeploymentWithoutTheModelDeploymentNodeIsRefused(t *testing.T) {
	e := newEnv(t)
	s := e.ownedSetup(t)
	e.exec(t, `DELETE FROM virtual_entities WHERE entity_type = 'model_deployment' AND entity_id = $1`, s.owned.UUID())
	_, err := e.store.Get(e.projectUser(t, deployment.Type(), modeldeployment.Kind{}.Type()), s.owned)
	wantKind(t, err, errcode.Forbidden)
}

// The stores below name the deployment as deployment; the decision is that of its owner.
func TestLabelHistoryAndMetricRunFollowTheOwner(t *testing.T) {
	e := newEnv(t)
	s := e.ownedSetup(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	pools := db.NewPools(e.pool, nil, nil, "")
	labels, err := entitylabelstore.New(entitylabelstore.Deps{Pools: pools, Gate: gate, Audit: noAudit{}, Positions: writepos.New()})
	if err != nil {
		t.Fatal(err)
	}
	histories, err := historystore.New(historystore.Deps{Pools: pools, Gate: gate, Positions: writepos.New()})
	if err != nil {
		t.Fatal(err)
	}
	presets, err := metricpresetstore.New(metricpresetstore.Deps{Pools: pools, Gate: gate, Audit: noAudit{}, Graph: graph.New(), Positions: writepos.New()})
	if err != nil {
		t.Fatal(err)
	}
	target := metricpreset.TargetSession
	preset, err := presets.Create(e.admin, metricpreset.CreateInput{
		Name: "cpu", MetricName: "backendai_container_utilization",
		QueryTemplate: `sum(backendai_container_utilization{${{labels}}})`, TargetType: &target,
	})
	if err != nil {
		t.Fatal(err)
	}
	access, err := preset.ScopedAccess(metricpreset.Scope{Kind: metricpreset.ScopeDeployment, ID: s.owned.UUID()})
	if err != nil {
		t.Fatal(err)
	}
	runtime := s.owned.Runtime()
	calls := map[string]func(context.Context) error{
		"label": func(ctx context.Context) error {
			_, err := labels.Set(ctx, entitylabel.SetInput{Target: runtime, Key: "tier", Value: "gold"})
			return err
		},
		"history": func(ctx context.Context) error {
			_, err := histories.ScopedSearch(ctx, []history.Target{{Type: runtime.Type, ID: runtime.UUID}}, history.SearchInput{})
			return err
		},
		"metric run": func(ctx context.Context) error { return presets.Authorize(ctx, preset, access) },
	}
	generic := e.projectUser(t, deployment.Type())
	model := e.projectUser(t, modeldeployment.Kind{}.Type())
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			wantKind(t, call(generic), errcode.Forbidden)
			if err := call(model); err != nil {
				t.Fatal(err)
			}
		})
	}
}
