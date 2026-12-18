package workerexecutionenvironment_test

import (
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/secret"
	workerexecutionenvironment "github.com/lablup/backend.ai/internal/store/worker/executionenvironment"
)

const kek = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

func TestListReadsTheSettingsAndTheNameOfTheResourceGroup(t *testing.T) {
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
		`INSERT INTO execution_environments (name, kind, resource_group_id) VALUES ('plain', 'fake', $1)`,
		`INSERT INTO execution_environments (name, kind, resource_group_id, gpu_driver, gpu_device_classes, gpu_device_attributes, entrypoint_image, disable_pod_groups)
		 VALUES ('gpu', 'fake', $1, 'gpu.example.com', '{"cuda.mem": "gpu-class"}', '{"type": "gpu"}', 'cr.example/entrypoint:1', true)`,
	} {
		if _, err := pool.Exec(t.Context(), q, group); err != nil {
			t.Fatal(err)
		}
	}
	regs, err := store.List(t.Context())
	if err != nil || len(regs) != 2 {
		t.Fatalf("List = %d registrations, %v, want 2", len(regs), err)
	}
	byName := map[string]int{}
	for i, r := range regs {
		byName[r.Name] = i
		if r.ResourceGroupName != "gpu-pool" || r.Unavailable != "" {
			t.Errorf("%s: resource group %q, unavailable %q", r.Name, r.ResourceGroupName, r.Unavailable)
		}
	}
	plain, gpu := regs[byName["plain"]], regs[byName["gpu"]]
	if s := plain.Settings; s.GPUDriver != nil || s.GPUDeviceClasses != nil || s.EntrypointImage != nil || s.DisablePodGroups {
		t.Errorf("plain settings = %+v, want the defaults", s)
	}
	if gpu.GPUDriver == nil || *gpu.GPUDriver != "gpu.example.com" || *gpu.EntrypointImage != "cr.example/entrypoint:1" || !gpu.DisablePodGroups ||
		!reflect.DeepEqual(gpu.GPUDeviceClasses, map[string]string{"cuda.mem": "gpu-class"}) || !reflect.DeepEqual(gpu.GPUDeviceAttributes, map[string]string{"type": "gpu"}) {
		t.Errorf("gpu settings = %+v", gpu.Settings)
	}
}
