package executionenvironmentstore_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	executionenvironmentstore "github.com/lablup/backend.ai/internal/store/api/executionenvironment"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster"
)

const tokenSecret = "s3cr3t-token-value"

func TestKubernetesEnvironmentShowsTheReferenceAndNeverTheToken(t *testing.T) {
	e := newEnv(t)
	cred := e.credential(t, "cluster-a-token", tokenSecret)
	address, namespace, bundle := "https://kube.example.com:6443", "backend-ai", "-----BEGIN CERTIFICATE-----"
	created, err := e.store.Create(e.admin, executionenvironment.CreateInput{
		Name: "cluster-a", Kind: executionenvironment.KindKubernetes, APIAddress: &address, CABundle: &bundle,
		CredentialID: &cred, Namespace: &namespace,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.APIAddress == nil || *got.APIAddress != address || got.CredentialID == nil || *got.CredentialID != cred {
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
	if _, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "bare", Kind: executionenvironment.KindKubernetes}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a kubernetes environment with no address = %v, want InvalidInput", err)
	}
}

func TestCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	key := "pool"
	created, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "local", Kind: executionenvironment.KindFake, NodeLabelKey: &key})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "local" || created.Kind != executionenvironment.KindFake || created.NodeLabelKey != nil {
		t.Fatalf("created = %+v", created)
	}
	updated, err := e.store.Update(e.admin, created.ID, executionenvironment.UpdateInput{NodeLabelKey: patch.Set("pool"), DataGID: patch.Set(int32(1000))})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "local" || updated.NodeLabelKey != nil || updated.DataGID == nil || *updated.DataGID != 1000 || !updated.UpdatedAt.After(created.UpdatedAt) {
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

func TestUpdateRecordsOneAuditRecordOfTheEnvironment(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "local", Kind: executionenvironment.KindFake})
	if err != nil {
		t.Fatal(err)
	}
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	store := buildStore(t, e.pool, singletons, clientipmaskingstoretest.Recorder(t))
	if _, err := store.Update(e.admin, created.ID, executionenvironment.UpdateInput{DataGID: patch.Set(int32(1000))}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE entity_type = 'execution_environment' AND entity_id = $1`, created.ID.UUID()).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit records of the environment = %d, %v, want 1", n, err)
	}
}

func TestNameConflict(t *testing.T) {
	e := newEnv(t)
	in := executionenvironment.CreateInput{Name: "cli", Kind: executionenvironment.KindFake}
	if _, err := e.store.Create(e.admin, in); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a taken name = %v, want Conflict", err)
	}
	in.Name = "cli2"
	if _, err := e.store.Create(e.admin, in); err != nil {
		t.Fatal(err)
	}
}

func TestUserIsRefused(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.user, executionenvironment.CreateInput{Name: "x", Kind: executionenvironment.KindFake}); !errors.Is(err, errcode.Forbidden) {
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
		v, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: n, Kind: executionenvironment.KindFake})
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
	basic := e.credentialOfKind(t, "basic-cred", "basic")
	address, namespace := "https://kube.example.com", "ns"
	in := executionenvironment.CreateInput{Name: "k", Kind: executionenvironment.KindKubernetes, APIAddress: &address, CredentialID: &basic, Namespace: &namespace}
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
	created, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "busy", Kind: executionenvironment.KindFake})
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
	plain, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "plain", Kind: executionenvironment.KindFake})
	if err != nil {
		t.Fatal(err)
	}
	if s := plain.Settings; s.GPUDriver != nil || s.GPUDeviceAttributes != nil || s.EntrypointImage != nil || s.DisablePodGroups || s.GatewayNamespace != nil {
		t.Fatalf("an environment with no setting = %+v, want the defaults", s)
	}
	settings := executionenvironment.Settings{
		GPUDriver: ptr("gpu.example.com"), GPUDeviceClass: ptr("gpu.example.com"), GPUMemoryCapacity: ptr("example.com/memory"),
		GPUModelAttribute: ptr("model"), GPUGenerationAttribute: ptr("example.com/generation"), GPUUUIDAttribute: ptr("id"),
		GPUDeviceAttributes: map[string]string{"type": "gpu"},
		EntrypointImage:     ptr("cr.example/entrypoint:1"), KernelServiceAccount: ptr("kernel"), VolumePVCPrefix: ptr("vol-"),
		ClusterDomain: ptr("k8s.example.com"), DisablePodGroups: true, NetworkIsolation: true, GatewayNamespace: ptr("gateways"),
	}
	created, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "gpu", Kind: executionenvironment.KindFake, Settings: settings})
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
		GPUModelAttribute: patch.Set("name"), GPUGenerationAttribute: patch.Null[string](),
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := settings
	want.GPUDriver, want.GPUDeviceAttributes, want.EntrypointImage, want.DisablePodGroups = ptr("other.example.com"), map[string]string{}, nil, false
	want.NetworkIsolation, want.GatewayNamespace = false, nil
	want.GPUModelAttribute, want.GPUGenerationAttribute = ptr("name"), nil
	if !reflect.DeepEqual(changed.Settings, want) {
		t.Fatalf("updated settings = %+v, want %+v", changed.Settings, want)
	}
	left, err := e.store.Update(e.admin, created.ID, executionenvironment.UpdateInput{NodeLabelKey: patch.Set("pool")})
	if err != nil || !reflect.DeepEqual(left.Settings, want) {
		t.Fatalf("an update that leaves the settings out = %+v, %v, want them kept", left.Settings, err)
	}
	if _, err := e.store.Update(e.admin, created.ID, executionenvironment.UpdateInput{SettingsUpdate: executionenvironment.SettingsUpdate{GPUDriver: patch.Set("Bad Driver")}}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an invalid driver = %v, want InvalidInput", err)
	}
	bad := executionenvironment.CreateInput{Name: "bad", Kind: executionenvironment.KindFake, Settings: executionenvironment.Settings{GPUDeviceAttributes: map[string]string{"gpu-type": "x"}}}
	if _, err := e.store.Create(e.admin, bad); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an attribute name that is not an identifier = %v, want InvalidInput", err)
	}
}

// selectValues gives the group the environment and the node label values.
func (e *env) selectValues(t *testing.T, group entity.ResourceGroupID, id entity.ExecutionEnvironmentID, values ...string) {
	t.Helper()
	sel := groupcluster.Selection{Group: group, Cluster: id, Values: values}
	if err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error { return groupcluster.New().Set(t.Context(), tx, sel, errcode.Update) }); err != nil {
		t.Fatal(err)
	}
}

// leave takes the environment from the group.
func (e *env) leave(t *testing.T, group entity.ResourceGroupID, id entity.ExecutionEnvironmentID) {
	t.Helper()
	sel := groupcluster.Selection{Group: group, Cluster: id}
	if err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error { return groupcluster.New().Leave(t.Context(), tx, sel, errcode.Update) }); err != nil {
		t.Fatal(err)
	}
}

// kubernetes is the input of a Kubernetes environment with a credential of its own.
func (e *env) kubernetes(t *testing.T, name string) executionenvironment.CreateInput {
	t.Helper()
	cred := e.credential(t, name+"-token", tokenSecret)
	address, namespace := "https://kube.example.com", "ns"
	return executionenvironment.CreateInput{Name: name, Kind: executionenvironment.KindKubernetes, APIAddress: &address, CredentialID: &cred, Namespace: &namespace}
}

func TestAnEnvironmentAResourceGroupHasCannotBePurged(t *testing.T) {
	e := newEnv(t)
	labeled, err := e.store.Create(e.admin, e.kubernetes(t, "kube"))
	if err != nil {
		t.Fatal(err)
	}
	fake, err := e.store.Create(e.admin, executionenvironment.CreateInput{Name: "local", Kind: executionenvironment.KindFake})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id     entity.ExecutionEnvironmentID
		group  entity.ResourceGroupID
		values []string
	}{
		{labeled.ID, e.resourceGroup(t, "labeled"), []string{"a"}},
		{fake.ID, e.resourceGroup(t, "fake"), nil},
	} {
		e.selectValues(t, c.group, c.id, c.values...)
		if _, err := e.store.Purge(e.admin, c.id); !errors.Is(err, errcode.Conflict) {
			t.Fatalf("purge of an environment of a group = %v, want Conflict", err)
		}
		e.leave(t, c.group, c.id)
		if _, err := e.store.Purge(e.admin, c.id); err != nil {
			t.Fatalf("purge after the group left = %v", err)
		}
	}
}

func TestTheNodeLabelKeyOfASelectedEnvironmentDoesNotChange(t *testing.T) {
	e := newEnv(t)
	in := e.kubernetes(t, "kube")
	bad := "pool=gpu"
	in.NodeLabelKey = &bad
	if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a key with a value = %v, want InvalidInput", err)
	}
	in.NodeLabelKey = nil
	created, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	wantKey := func(got executionenvironment.ExecutionEnvironment, err error, key string) {
		t.Helper()
		if err != nil || got.NodeLabelKey == nil || *got.NodeLabelKey != key {
			t.Fatalf("node label key = %v, %v, want %q", got.NodeLabelKey, err, key)
		}
	}
	wantKey(created, nil, executionenvironment.DefaultNodeLabelKey)
	group := e.resourceGroup(t, "g")
	e.selectValues(t, group, created.ID, "a")
	changed := executionenvironment.UpdateInput{NodeLabelKey: patch.Set("pool")}
	if _, err := e.store.Update(e.admin, created.ID, changed); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("another key of a selected environment = %v, want Conflict", err)
	}
	same, err := e.store.Update(e.admin, created.ID, executionenvironment.UpdateInput{NodeLabelKey: patch.Null[string]()})
	wantKey(same, err, executionenvironment.DefaultNodeLabelKey)
	e.leave(t, group, created.ID)
	moved, err := e.store.Update(e.admin, created.ID, changed)
	wantKey(moved, err, "pool")
	back, err := e.store.Update(e.admin, created.ID, executionenvironment.UpdateInput{NodeLabelKey: patch.Null[string]()})
	wantKey(back, err, executionenvironment.DefaultNodeLabelKey)
}

func ptr[T any](v T) *T { return &v }
