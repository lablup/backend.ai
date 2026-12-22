package deploymentstore_test

import (
	"context"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/entitylabel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	entitylabelstore "github.com/lablup/backend.ai/internal/store/api/entitylabel"
	historystore "github.com/lablup/backend.ai/internal/store/api/history"
	metricpresetstore "github.com/lablup/backend.ai/internal/store/api/metricpreset"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// A list reads the owner as a single read does, by the model_deployments row, so a managed_by
// that disagrees with it does not split the two.
func TestListFollowsTheRowOfTheOwner(t *testing.T) {
	e := newEnv(t)
	s := e.ownedSetup(t)
	e.exec(t, `UPDATE deployments SET managed_by = NULL WHERE id = $1`, s.owned.UUID())
	model := e.projectUser(t, modeldeployment.Kind{}.Type())
	if got := e.searchNames(t, model); !slices.Equal(got, []string{"owned"}) {
		t.Fatalf("names = %v", got)
	}
	if got := e.searchNames(t, e.projectUser(t, deployment.Type())); !slices.Equal(got, []string{"generic"}) {
		t.Fatalf("names = %v", got)
	}
	if _, err := e.store.Get(model, s.owned); err != nil {
		t.Fatal(err)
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
