package resourcegroupstore_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// addCluster inserts an environment with a node label key.
func (e *env) addCluster(t *testing.T, name string) entity.ExecutionEnvironmentID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind, node_label_key)
		VALUES ($1, 'fake', 'pool') RETURNING id`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ExecutionEnvironmentKind](id)
}

// wantCluster reads the group and compares its cluster and values.
func (e *env) wantCluster(t *testing.T, id entity.ResourceGroupID, cluster *entity.ExecutionEnvironmentID, values ...string) {
	t.Helper()
	got, err := e.store.Get(e.admin, id)
	if err != nil {
		t.Fatal(err)
	}
	checkCluster(t, got, cluster, values...)
}

func checkCluster(t *testing.T, got resourcegroup.ResourceGroup, cluster *entity.ExecutionEnvironmentID, values ...string) {
	t.Helper()
	same := got.ExecutionEnvironmentID == nil && cluster == nil ||
		got.ExecutionEnvironmentID != nil && cluster != nil && *got.ExecutionEnvironmentID == *cluster
	if !same || got.NodeLabelValues == nil || !slices.Equal(got.NodeLabelValues, values) {
		t.Errorf("%s: cluster = %v %q, want %v %q", got.Name, got.ExecutionEnvironmentID, got.NodeLabelValues, cluster, values)
	}
}

func clusterInput(cluster entity.ExecutionEnvironmentID, values ...string) resourcegroup.UpdateInput {
	return resourcegroup.UpdateInput{ExecutionEnvironmentID: patch.Set(cluster), NodeLabelValues: values}
}

func TestTheClusterAndTheValuesAreReadInOrder(t *testing.T) {
	e := newEnv(t)
	cluster := e.addCluster(t, "shared")
	created, err := e.store.Create(e.admin, resourcegroup.CreateInput{Name: "gpu", ExecutionEnvironmentID: &cluster, NodeLabelValues: []string{"b", "a"}})
	if err != nil {
		t.Fatal(err)
	}
	checkCluster(t, created, &cluster, "b", "a")
	e.wantCluster(t, created.ID, &cluster, "b", "a")
	plain := e.create(t, "plain")
	checkCluster(t, plain, nil)

	many, err := e.store.BulkGet(e.admin, []entity.ResourceGroupID{created.ID})
	if err != nil || len(many.Successes) != 1 {
		t.Fatalf("bulk get = %+v, %v", many, err)
	}
	checkCluster(t, many.Successes[0], &cluster, "b", "a")

	d := e.addDomain(t)
	if _, err := e.store.Domains().Link(e.admin, domainPair(d, created)); err != nil {
		t.Fatal(err)
	}
	search, err := e.store.GlobalSearch(e.admin, resourcegroup.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(search.Items, func(rg resourcegroup.ResourceGroup) bool { return rg.ID == created.ID })
	if i < 0 {
		t.Fatal("the group is not in the search")
	}
	checkCluster(t, search.Items[i], &cluster, "b", "a")
	scoped, err := e.store.ScopedSearch(e.admin, []resourcegroup.Scope{resourcegroup.DomainScope(d)}, resourcegroup.SearchInput{})
	if err != nil || len(scoped.Items) != 1 {
		t.Fatalf("scoped search = %+v, %v", scoped, err)
	}
	checkCluster(t, scoped.Items[0], &cluster, "b", "a")
}

func TestAValueAnotherGroupSelectedIsAConflict(t *testing.T) {
	e := newEnv(t)
	cluster := e.addCluster(t, "shared")
	if _, err := e.store.Create(e.admin, resourcegroup.CreateInput{Name: "first", ExecutionEnvironmentID: &cluster, NodeLabelValues: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	second := resourcegroup.CreateInput{Name: "second", ExecutionEnvironmentID: &cluster, NodeLabelValues: []string{"a"}}
	if _, err := e.store.Create(e.admin, second); !errors.Is(err, errcode.Conflict) {
		t.Errorf("create with a taken value: %v, want a conflict", err)
	}
	other := e.create(t, "second") // the refused create left no row
	if _, err := e.store.Update(e.admin, other.ID, clusterInput(cluster, "a")); !errors.Is(err, errcode.Conflict) {
		t.Errorf("update with a taken value: %v, want a conflict", err)
	}
	e.wantCluster(t, other.ID, nil)
}

func TestAGroupWithAgentsKeepsItsCluster(t *testing.T) {
	e := newEnv(t)
	cluster, next := e.addCluster(t, "one"), e.addCluster(t, "two")
	rg := e.create(t, "gpu")
	first := e.create(t, "first")
	e.addAgent(t, first, "a0", agentKind{schedulable: true})
	if _, err := e.store.Update(e.admin, first.ID, clusterInput(cluster, "z")); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a first cluster with an agent: %v, want a conflict", err)
	}
	e.wantCluster(t, first.ID, nil)
	if _, err := e.store.Update(e.admin, rg.ID, clusterInput(cluster, "a")); err != nil {
		t.Fatal(err)
	}
	agent := e.addAgent(t, rg, "a1", agentKind{schedulable: true})

	clearing := resourcegroup.UpdateInput{ExecutionEnvironmentID: patch.Null[entity.ExecutionEnvironmentID]()}
	for name, in := range map[string]resourcegroup.UpdateInput{"another": clusterInput(next, "a"), "none": clearing} {
		if _, err := e.store.Update(e.admin, rg.ID, in); !errors.Is(err, errcode.Conflict) {
			t.Errorf("%s cluster with an agent: %v, want a conflict", name, err)
		}
	}
	e.wantCluster(t, rg.ID, &cluster, "a")
	got, err := e.store.Update(e.admin, rg.ID, resourcegroup.UpdateInput{NodeLabelValues: []string{"b", "c"}})
	if err != nil {
		t.Fatal(err)
	}
	checkCluster(t, got, &cluster, "b", "c")

	if _, err := e.pool.Exec(t.Context(), `DELETE FROM agents WHERE id = $1`, agent); err != nil {
		t.Fatal(err)
	}
	if got, err = e.store.Update(e.admin, rg.ID, clusterInput(next, "d")); err != nil {
		t.Fatal(err)
	}
	checkCluster(t, got, &next, "d")
	if got, err = e.store.Update(e.admin, rg.ID, clearing); err != nil {
		t.Fatal(err)
	}
	checkCluster(t, got, nil)
	if _, err := e.store.Update(e.admin, rg.ID, resourcegroup.UpdateInput{NodeLabelValues: []string{"a"}}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("values of a group with no cluster: %v, want invalid input", err)
	}
}

func TestSettingAClusterNeedsItsRead(t *testing.T) {
	e := newEnv(t)
	cluster := e.addCluster(t, "shared")
	rg := e.create(t, "gpu")
	user := e.userWithUpdate(t)
	in := clusterInput(cluster, "a")
	in.Description = patch.Set("changed")
	if _, err := e.store.Update(user, rg.ID, in); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a user without the read of the cluster: %v, want forbidden", err)
	}
	got, err := e.store.Get(e.admin, rg.ID)
	if err != nil || got.Description != nil {
		t.Errorf("after the refusal = %+v, %v, want nothing stored", got, err)
	}
	checkCluster(t, got, nil)
	values := resourcegroup.UpdateInput{NodeLabelValues: []string{"a"}}
	if _, err := e.store.Update(e.user, rg.ID, values); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("values by a user without the update: %v, want forbidden", err)
	}
}

func TestAFailedItemDoesNotUndoTheOtherClusters(t *testing.T) {
	e := newEnv(t)
	cluster := e.addCluster(t, "shared")
	a, b, c := e.create(t, "a"), e.create(t, "b"), e.create(t, "c")
	no := false
	res, err := e.store.PartialBulkUpdate(e.admin, []resourcegroup.UpdateItem{
		{ID: a.ID, Input: clusterInput(cluster, "x")},
		{ID: b.ID, Input: clusterInput(cluster, "x")},
		{ID: c.ID, Input: resourcegroup.UpdateInput{IsActive: &no}},
	})
	if err != nil || len(res.Successes) != 2 || len(res.Failed) != 1 || res.Failed[0].ID != b.ID || !errors.Is(res.Failed[0].Err, errcode.Conflict) {
		t.Fatalf("bulk update = %+v, %v", res, err)
	}
	e.wantCluster(t, a.ID, &cluster, "x")
	e.wantCluster(t, b.ID, nil)
}
