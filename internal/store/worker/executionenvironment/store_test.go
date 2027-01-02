package workerexecutionenvironment_test

import (
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster"
	workerexecutionenvironment "github.com/lablup/backend.ai/internal/store/worker/executionenvironment"
)

const kek = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

func TestListReadsTheSettings(t *testing.T) {
	pool := dbtest.New(t)
	p, err := secret.NewConfigProvider(secret.ConfigProviderOptions{ActiveKeyID: "k", Keys: map[string]string{"k": kek}})
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secret.NewPool([]secret.KeyProvider{p}, secret.ProviderConfig)
	if err != nil {
		t.Fatal(err)
	}
	store, err := workerexecutionenvironment.New(pool, secrets)
	if err != nil {
		t.Fatal(err)
	}
	var profile, group uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`).Scan(&profile); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `INSERT INTO resource_groups (name, is_default, scheduling_profile_id) VALUES ('gpu-pool', true, $1) RETURNING id`, profile).Scan(&group); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO execution_environments (name, kind) VALUES ('plain', 'fake')`,
		`INSERT INTO execution_environments (name, kind, network_isolation, gateway_namespace) VALUES ('open', 'fake', false, 'gateways')`,
		`INSERT INTO execution_environments (name, kind, gpu_driver, gpu_device_attributes, entrypoint_image, disable_pod_groups, gpu_model_attribute, gpu_generation_attribute, gpu_uuid_attribute)
		 VALUES ('gpu', 'fake', 'gpu.example.com', '{"type": "gpu"}', 'cr.example/entrypoint:1', true, 'model', 'generation', 'id')`,
	} {
		if _, err := pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	// The group belongs to plain. labeled has a node label key, so its group is not listed.
	var other uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO resource_groups (name, is_default, scheduling_profile_id) VALUES ('labeled-pool', false, $1) RETURNING id`, profile).Scan(&other); err != nil {
		t.Fatal(err)
	}
	var plainID, labeledID uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT id FROM execution_environments WHERE name = 'plain'`).Scan(&plainID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind, node_label_key) VALUES ('labeled', 'fake', 'pool') RETURNING id`).Scan(&labeledID); err != nil {
		t.Fatal(err)
	}
	for _, sel := range []groupcluster.Selection{
		{Group: entity.NewID[entity.ResourceGroupKind](group), Cluster: entity.NewID[entity.ExecutionEnvironmentKind](plainID)},
		{Group: entity.NewID[entity.ResourceGroupKind](other), Cluster: entity.NewID[entity.ExecutionEnvironmentKind](labeledID), Values: []string{"a"}},
	} {
		if err := dbtest.InTx(t, pool, func(tx pgx.Tx) error { return groupcluster.New().Set(t.Context(), tx, sel, errcode.Update) }); err != nil {
			t.Fatal(err)
		}
	}
	regs, err := store.List(t.Context())
	if err != nil || len(regs) != 4 {
		t.Fatalf("List = %d registrations, %v, want 4", len(regs), err)
	}
	byName := map[string]int{}
	for i, r := range regs {
		byName[r.Name] = i
		if r.Unavailable != "" {
			t.Errorf("%s: unavailable %q", r.Name, r.Unavailable)
		}
	}
	plain, gpu, open := regs[byName["plain"]], regs[byName["gpu"]], regs[byName["open"]]
	if plain.ClusterGroupID == nil || plain.ClusterGroupID.UUID() != group {
		t.Errorf("plain group = %v, want %s", plain.ClusterGroupID, group)
	}
	if labeled := regs[byName["labeled"]]; open.ClusterGroupID != nil || labeled.ClusterGroupID != nil {
		t.Errorf("groups of open = %v, of labeled = %v, want none", open.ClusterGroupID, labeled.ClusterGroupID)
	}
	if !plain.NetworkIsolation || plain.GatewayNamespace != nil || !gpu.NetworkIsolation {
		t.Errorf("plain = %+v, want the isolation on by default and no namespace", plain.Settings)
	}
	if open.NetworkIsolation || open.GatewayNamespace == nil || *open.GatewayNamespace != "gateways" {
		t.Errorf("open = %+v, want the isolation off and the namespace", open.Settings)
	}
	if s := plain.Settings; s.GPUDriver != nil || s.GPUDeviceAttributes != nil || s.EntrypointImage != nil || s.DisablePodGroups {
		t.Errorf("plain settings = %+v, want the defaults", s)
	}
	if gpu.GPUDriver == nil || *gpu.GPUDriver != "gpu.example.com" || *gpu.EntrypointImage != "cr.example/entrypoint:1" || !gpu.DisablePodGroups ||
		!reflect.DeepEqual(gpu.GPUDeviceAttributes, map[string]string{"type": "gpu"}) {
		t.Errorf("gpu settings = %+v", gpu.Settings)
	}
	if !reflect.DeepEqual([]*string{gpu.GPUModelAttribute, gpu.GPUGenerationAttribute, gpu.GPUUUIDAttribute}, []*string{ptr("model"), ptr("generation"), ptr("id")}) {
		t.Errorf("gpu attribute names = %+v", gpu.Settings)
	}
}

func ptr(s string) *string { return &s }

// The capabilities are written when they differ, without a change of updated_at, by which the
// registry builds an environment again.
func TestRecordCapabilitiesWritesWhatDiffers(t *testing.T) {
	pool := dbtest.New(t)
	p, err := secret.NewConfigProvider(secret.ConfigProviderOptions{ActiveKeyID: "k", Keys: map[string]string{"k": kek}})
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secret.NewPool([]secret.KeyProvider{p}, secret.ProviderConfig)
	if err != nil {
		t.Fatal(err)
	}
	store, err := workerexecutionenvironment.New(pool, secrets)
	if err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind, updated_at) VALUES ('env', 'fake', '2000-01-01') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	type written struct {
		version           uint32
		places, unchanged bool
	}
	row := func() (w written) {
		t.Helper()
		err := pool.QueryRow(t.Context(), `SELECT xmin, (capabilities->>'places_replicas')::boolean, updated_at = '2000-01-01'
			FROM execution_environments WHERE id = $1`, id).Scan(&w.version, &w.places, &w.unchanged)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	record := func() {
		t.Helper()
		err := store.RecordCapabilities(t.Context(), entity.NewID[entity.ExecutionEnvironmentKind](id), executionenvironment.Capabilities{PlacesReplicas: true})
		if err != nil {
			t.Fatal(err)
		}
	}
	record()
	first := row()
	if !first.places || !first.unchanged {
		t.Errorf("places = %t, updated_at unchanged = %t, want both", first.places, first.unchanged)
	}
	record()
	if row().version != first.version {
		t.Error("the same capabilities wrote the row again")
	}
}
