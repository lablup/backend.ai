package executionenvironmentstore_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/patch"
	executionenvironmentstore "github.com/lablup/backend.ai/internal/store/api/executionenvironment"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster"
)

const tokenSecret = "s3cr3t-token-value"

func TestKubernetesEnvironmentShowsTheReferenceAndNeverTheToken(t *testing.T) {
	e := newEnv(t)
	group := e.resourceGroup(t, "k8s")
	cred := e.credential(t, "cluster-a-token", tokenSecret)
	address, namespace, bundle := "https://kube.example.com:6443", "backend-ai", "-----BEGIN CERTIFICATE-----"
	created, err := e.store.Create(e.admin, executionenvironment.CreateInput{
		Name: "cluster-a", Kind: executionenvironment.KindKubernetes, APIAddress: &address, CABundle: &bundle,
		CredentialID: &cred, Namespace: &namespace, ResourceGroupID: group,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.APIAddress == nil || *got.APIAddress != address || got.CredentialID == nil || *got.CredentialID != cred || got.ResourceGroupID != group {
		t.Fatalf("Get = %+v, want the address and the credential reference", got)
	}
	for _, v := range []any{created, got} {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), tokenSecret) {
			t.Fatalf("the token is in %s", raw)
		}
	}
	res, err := e.store.GlobalSearch(e.admin, executionenvironment.SearchInput{})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("GlobalSearch = %+v, %v", res, err)
	}
	raw, _ := json.Marshal(res)
	if strings.Contains(string(raw), tokenSecret) {
		t.Fatalf("the token is in the search result %s", raw)
	}
}

func TestKubernetesNeedsAddressCredentialAndNamespace(t *testing.T) {
	e := newEnv(t)
	group := e.resourceGroup(t, "k8s")
	if _, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "bare", Kind: executionenvironment.KindKubernetes, ResourceGroupID: group}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a kubernetes environment with no address = %v, want InvalidInput", err)
	}
}

func TestCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	group := e.resourceGroup(t, "fake-group")
	label := "pool=gpu"
	created, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "local", Kind: executionenvironment.KindFake, ResourceGroupID: group, NodePoolLabel: &label})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "local" || created.Kind != executionenvironment.KindFake || created.NodePoolLabel == nil || *created.NodePoolLabel != label {
		t.Fatalf("created = %+v", created)
	}
	updated, err := e.store.Update(e.admin, created.ID, executionenvironment.UpdateInput{NodePoolLabel: patch.Null[string](), DataGID: patch.Set(int32(1000))})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "local" || updated.NodePoolLabel != nil || updated.DataGID == nil || *updated.DataGID != 1000 || !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("updated = %+v", updated)
	}
	cleared, err := e.store.Update(e.admin, created.ID, executionenvironment.UpdateInput{DataGID: patch.Null[int32]()})
	if err != nil || cleared.DataGID != nil {
		t.Fatalf("clearing the data gid = %+v, %v", cleared, err)
	}
	purged, err := e.store.Purge(e.admin, created.ID)
	if err != nil || purged.ID != created.ID {
		t.Fatalf("Purge = %+v, %v", purged, err)
	}
	if _, err := e.store.Get(e.admin, created.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get after the purge = %v, want NotFound", err)
	}
	var nodes int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM virtual_entities WHERE entity_type = 'execution_environment' AND entity_id = $1`, created.ID.UUID()).Scan(&nodes); err != nil || nodes != 0 {
		t.Fatalf("graph node after the purge: %d, %v", nodes, err)
	}
}

func TestNameConflict(t *testing.T) {
	e := newEnv(t)
	group := e.resourceGroup(t, "g")
	in := executionenvironment.CreateInput{Name: "cli", Kind: executionenvironment.KindFake, ResourceGroupID: group}
	if _, err := e.store.Create(e.admin, in); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a taken name = %v, want Conflict", err)
	}
	in.Name, in.ResourceGroupID = "cli2", e.resourceGroup(t, "g2")
	if _, err := e.store.Create(e.admin, in); err != nil {
		t.Fatal(err)
	}
}

func TestUserIsRefused(t *testing.T) {
	e := newEnv(t)
	group := e.resourceGroup(t, "g")
	if _, err := e.store.Create(e.user, executionenvironment.CreateInput{Name: "x", Kind: executionenvironment.KindFake, ResourceGroupID: group}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.GlobalSearch(e.user, executionenvironment.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("global search by a user = %v, want Forbidden", err)
	}
}

func TestSearchAndBulk(t *testing.T) {
	e := newEnv(t)
	ids := make(map[string]executionenvironment.ExecutionEnvironment)
	for _, n := range []string{"a", "b", "c"} {
		group := e.resourceGroup(t, "g-"+n)
		v, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: n, Kind: executionenvironment.KindFake, ResourceGroupID: group})
		if err != nil {
			t.Fatal(err)
		}
		ids[n] = v
	}
	res, err := e.store.GlobalSearch(e.admin, executionenvironment.SearchInput{Filter: executionenvironment.Filter{Name: stringEq("b")}})
	if err != nil || len(res.Items) != 1 || res.Items[0].Name != "b" {
		t.Fatalf("GlobalSearch = %+v, %v", res, err)
	}
	purged, err := e.store.PartialBulkPurge(e.admin, []executionenvironmentID{ids["a"].ID, ids["c"].ID})
	if err != nil || len(purged.Successes) != 2 || len(purged.Failed) != 0 {
		t.Fatalf("PartialBulkPurge = %+v, %v", purged, err)
	}
	again, err := e.store.PartialBulkPurge(e.admin, []executionenvironmentID{ids["a"].ID})
	if err != nil || len(again.Failed) != 1 || !errors.Is(again.Failed[0].Err, errcode.NotFound) {
		t.Fatalf("purge of a purged row = %+v, %v", again, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := executionenvironmentstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

func TestCredentialMustBeATokenAndReadable(t *testing.T) {
	e := newEnv(t)
	group := e.resourceGroup(t, "g")
	basic := e.credentialOfKind(t, "basic-cred", "basic")
	address, namespace := "https://kube.example.com", "ns"
	in := executionenvironment.CreateInput{Name: "k", Kind: executionenvironment.KindKubernetes, APIAddress: &address, CredentialID: &basic, Namespace: &namespace, ResourceGroupID: group}
	if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a basic credential = %v, want InvalidInput", err)
	}
	token := e.credential(t, "token-cred", tokenSecret)
	in.CredentialID = &token
	created, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, created.ID, executionenvironment.UpdateInput{CredentialID: &basic}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an update to a basic credential = %v, want InvalidInput", err)
	}
	missing := entity.NewID[entity.CredentialKind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.Update(e.admin, created.ID, executionenvironment.UpdateInput{CredentialID: &missing}); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("an update to a credential that does not exist = %v, want NotFound", err)
	}
}

func TestAnEnvironmentThatAnAgentNamesCannotBePurged(t *testing.T) {
	e := newEnv(t)
	group := e.resourceGroup(t, "g")
	created, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "busy", Kind: executionenvironment.KindFake, ResourceGroupID: group})
	if err != nil {
		t.Fatal(err)
	}
	e.agentIn(t, "busy_node-1", group, created.ID)
	if _, err := e.store.Purge(e.admin, created.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("purge with an agent = %v, want Conflict", err)
	}
	if _, err := e.store.Get(e.admin, created.ID); err != nil {
		t.Fatalf("the environment is gone: %v", err)
	}
	if _, err := e.pool.Exec(t.Context(), `DELETE FROM agents WHERE name = 'busy_node-1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, created.ID); err != nil {
		t.Fatalf("purge without an agent = %v", err)
	}
}

func TestTheGPUAndPodSettingsAreStoredChangedAndCleared(t *testing.T) {
	e := newEnv(t)
	group := e.resourceGroup(t, "g")
	plain, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "plain", Kind: executionenvironment.KindFake, ResourceGroupID: group})
	if err != nil {
		t.Fatal(err)
	}
	if s := plain.Settings; s.GPUDriver != nil || s.GPUDeviceAttributes != nil || s.EntrypointImage != nil || s.DisablePodGroups || s.GatewayNamespace != nil {
		t.Fatalf("an environment with no setting = %+v, want the defaults", s)
	}
	settings := executionenvironment.Settings{
		GPUDriver: ptr("gpu.example.com"), GPUDeviceClass: ptr("gpu.example.com"), GPUMemoryCapacity: ptr("example.com/memory"),
		GPUDeviceAttributes: map[string]string{"type": "gpu"},
		EntrypointImage:     ptr("cr.example/entrypoint:1"), KernelServiceAccount: ptr("kernel"), VolumePVCPrefix: ptr("vol-"),
		ClusterDomain: ptr("k8s.example.com"), DisablePodGroups: true, NetworkIsolation: true, GatewayNamespace: ptr("gateways"),
	}
	created, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "gpu", Kind: executionenvironment.KindFake, ResourceGroupID: e.resourceGroup(t, "gpu"), Settings: settings})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(created.Settings, settings) {
		t.Fatalf("created settings = %+v, want %+v", created.Settings, settings)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil || !reflect.DeepEqual(got.Settings, settings) {
		t.Fatalf("Get = %+v, %v, want the settings back", got.Settings, err)
	}
	found, err := e.store.GlobalSearch(e.admin, executionenvironment.SearchInput{Filter: executionenvironment.Filter{Name: stringEq("gpu")}})
	if err != nil || len(found.Items) != 1 || !reflect.DeepEqual(found.Items[0].Settings, settings) {
		t.Fatalf("GlobalSearch = %+v, %v, want the settings back", found, err)
	}

	off := false
	changed, err := e.store.Update(e.admin, created.ID, executionenvironment.UpdateInput{SettingsUpdate: executionenvironment.SettingsUpdate{
		GPUDriver:           patch.Set("other.example.com"),
		GPUDeviceAttributes: patch.Set(map[string]string{}), EntrypointImage: patch.Null[string](), DisablePodGroups: &off,
		NetworkIsolation: &off, GatewayNamespace: patch.Null[string](),
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := settings
	want.GPUDriver, want.GPUDeviceAttributes, want.EntrypointImage, want.DisablePodGroups = ptr("other.example.com"), map[string]string{}, nil, false
	want.NetworkIsolation, want.GatewayNamespace = false, nil
	if !reflect.DeepEqual(changed.Settings, want) {
		t.Fatalf("updated settings = %+v, want %+v", changed.Settings, want)
	}
	left, err := e.store.Update(e.admin, created.ID, executionenvironment.UpdateInput{NodePoolLabel: patch.Set("pool=gpu")})
	if err != nil || !reflect.DeepEqual(left.Settings, want) {
		t.Fatalf("an update that leaves the settings out = %+v, %v, want them kept", left.Settings, err)
	}
	if _, err := e.store.Update(e.admin, created.ID, executionenvironment.UpdateInput{SettingsUpdate: executionenvironment.SettingsUpdate{GPUDriver: patch.Set("Bad Driver")}}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an invalid driver = %v, want InvalidInput", err)
	}
	bad := executionenvironment.CreateInput{Name: "bad", Kind: executionenvironment.KindFake, ResourceGroupID: group, Settings: executionenvironment.Settings{GPUDeviceAttributes: map[string]string{"gpu-type": "x"}}}
	if _, err := e.store.Create(e.admin, bad); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an attribute name that is not an identifier = %v, want InvalidInput", err)
	}
}

// clusters returns "group environment key values" of every group that has a cluster, and fails
// when an old column of an environment differs from its group.
func (e *env) clusters(t *testing.T) []string {
	t.Helper()
	var differ int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM execution_environments x
		FULL JOIN resource_groups g ON g.id = x.resource_group_id AND g.execution_environment_id = x.id
		WHERE (x.id IS NOT NULL AND g.id IS NULL) OR (x.id IS NULL AND g.execution_environment_id IS NOT NULL)`).Scan(&differ); err != nil || differ != 0 {
		t.Fatalf("environments that differ from their group: %d, %v", differ, err)
	}
	rows, err := e.pool.Query(t.Context(), `SELECT g.name || ' ' || x.name || ' ' || COALESCE(x.node_label_key, '-') || ' ' || COALESCE(string_agg(v.value, ',' ORDER BY v.position), '-')
		FROM resource_groups g
		JOIN execution_environments x ON x.id = g.execution_environment_id
		LEFT JOIN resource_group_node_label_values v ON v.resource_group_id = g.id
		GROUP BY g.name, x.name, x.node_label_key ORDER BY g.name`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTheClusterOfTheResourceGroupFollowsTheRegistration(t *testing.T) {
	e := newEnv(t)
	first, second := e.resourceGroup(t, "first"), e.resourceGroup(t, "second")
	cred := e.credential(t, "token", tokenSecret)
	address, namespace := "https://kube.example.com", "ns"
	in := executionenvironment.CreateInput{Name: "kube", Kind: executionenvironment.KindKubernetes, APIAddress: &address, CredentialID: &cred, Namespace: &namespace, ResourceGroupID: first}
	created, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	check := func(step string, want ...string) {
		t.Helper()
		if got := e.clusters(t); !slices.Equal(got, want) {
			t.Fatalf("%s: clusters = %q, want %q", step, got, want)
		}
	}
	defaults := executionenvironment.DefaultNodeLabelKey + " " + executionenvironment.DefaultNodeLabelValue
	check("create", "first kube "+defaults)
	for _, step := range []struct {
		name string
		in   executionenvironment.UpdateInput
		want string
	}{
		{"label", executionenvironment.UpdateInput{NodePoolLabel: patch.Set("pool=gpu")}, "first kube pool gpu"},
		{"move", executionenvironment.UpdateInput{ResourceGroupID: &second}, "second kube pool gpu"},
		{"same group", executionenvironment.UpdateInput{ResourceGroupID: &second}, "second kube pool gpu"},
		{"other field", executionenvironment.UpdateInput{DataGID: patch.Set(int32(1))}, "second kube pool gpu"},
		{"clear", executionenvironment.UpdateInput{NodePoolLabel: patch.Null[string]()}, "second kube " + defaults},
	} {
		if _, err := e.store.Update(e.admin, created.ID, step.in); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		check(step.name, step.want)
	}
	if _, err := e.store.Purge(e.admin, created.ID); err != nil {
		t.Fatal(err)
	}
	check("purge")
}

func TestAResourceGroupTakesOneEnvironment(t *testing.T) {
	e := newEnv(t)
	taken, free := e.resourceGroup(t, "taken"), e.resourceGroup(t, "free")
	if _, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "one", Kind: executionenvironment.KindFake, ResourceGroupID: taken}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "two", Kind: executionenvironment.KindFake, ResourceGroupID: taken}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a create in a taken group = %v, want Conflict", err)
	}
	other, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "two", Kind: executionenvironment.KindFake, ResourceGroupID: free})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, other.ID, executionenvironment.UpdateInput{ResourceGroupID: &taken}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a move to a taken group = %v, want Conflict", err)
	}
	if got, want := e.clusters(t), []string{"free two - -", "taken one - -"}; !slices.Equal(got, want) {
		t.Fatalf("clusters = %q, want %q", got, want)
	}
}

func TestConcurrentRegistrationsInOneResourceGroupLeaveOne(t *testing.T) {
	e := newEnv(t)
	group := e.resourceGroup(t, "g")
	names := []string{"a", "b", "c", "d"}
	results := make(chan error, len(names))
	for _, name := range names {
		go func() {
			_, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: name, Kind: executionenvironment.KindFake, ResourceGroupID: group})
			results <- err
		}()
	}
	made := 0
	for range names {
		switch err := <-results; {
		case err == nil:
			made++
		case !errors.Is(err, errcode.Conflict):
			t.Errorf("a concurrent create = %v, want Conflict", err)
		}
	}
	if got := e.clusters(t); made != 1 || len(got) != 1 {
		t.Fatalf("made %d, clusters = %q, want one", made, got)
	}
}

// An environment that several groups select is updated through the group of the old column only.
func TestAnUpdateKeepsTheOtherGroupsOfTheEnvironment(t *testing.T) {
	e := newEnv(t)
	own, other := e.resourceGroup(t, "own"), e.resourceGroup(t, "other")
	moved := e.resourceGroup(t, "moved")
	cred := e.credential(t, "token", tokenSecret)
	address, namespace := "https://kube.example.com", "ns"
	created, err := e.store.Create(e.admin, executionenvironment.CreateInput{
		Name: "kube", Kind: executionenvironment.KindKubernetes, APIAddress: &address, CredentialID: &cred, Namespace: &namespace, ResourceGroupID: own,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return groupcluster.New().Set(t.Context(), tx, groupcluster.Selection{Group: other, Cluster: created.ID, Values: []string{"spare"}}, errcode.Update)
	}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		in    executionenvironment.UpdateInput
		group entity.ResourceGroupID
	}{
		{executionenvironment.UpdateInput{NodePoolLabel: patch.Set("pool=gpu")}, own},
		{executionenvironment.UpdateInput{ResourceGroupID: &moved}, moved},
	} {
		if _, err := e.store.Update(e.admin, created.ID, step.in); err != nil {
			t.Fatal(err)
		}
		rows, err := e.pool.Query(t.Context(), `SELECT g.id::text || ' ' || v.value FROM resource_groups g
			JOIN resource_group_node_label_values v ON v.resource_group_id = g.id AND v.execution_environment_id = g.execution_environment_id
			WHERE g.execution_environment_id = $1`, created.ID.UUID())
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		want := []string{step.group.String() + " gpu", other.String() + " spare"}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("clusters = %q, want %q", got, want)
		}
	}
}

func ptr[T any](v T) *T { return &v }
