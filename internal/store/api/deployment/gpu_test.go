package deploymentstore_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// A revision converts the GPU input as the session create does: shares by the share memory of the
// resource group and devices into cudaDevices.
func TestRevisionsConvertTheGPUInput(t *testing.T) {
	e := newEnv(t)
	e.exec(t, `UPDATE scheduling_profiles SET cuda_share_unit_memory = 1000 WHERE id = (SELECT scheduling_profile_id FROM resource_groups WHERE id = $1)`, e.group)
	image := e.image(t)
	gpu := func(name, quantity string) deployment.SlotInput {
		return deployment.SlotInput{SlotName: name, Quantity: quantity}
	}
	slots := func(rev deployment.Revision) map[string]string {
		out := map[string]string{}
		for _, s := range rev.Slots {
			out[s.SlotName] = strings.TrimSuffix(s.Quantity, ".000000")
		}
		return out
	}
	in := revisionOfPorts(image)
	in.Slots = []deployment.SlotInput{gpu(session.SlotCudaDevice, "1")}
	dep, err := e.store.Create(e.admin, deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group),
		Name: "gpu", Revision: in,
	}, deployment.ModelFile{})
	if err != nil {
		t.Fatal(err)
	}
	var first uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT target_revision_id FROM deployments WHERE id = $1`, dep.ID.UUID()).Scan(&first); err != nil {
		t.Fatal(err)
	}
	read, err := e.store.GetRevision(e.admin, entity.NewFieldID[deployment.RevisionKind](first))
	if err != nil || read.CudaDevices != 1 || slots(read)[session.SlotCudaMem] != "0" {
		t.Fatalf("the first revision = %d devices, %v, %v, want 1 device and cuda.mem 0", read.CudaDevices, slots(read), err)
	}

	listed, err := e.store.SearchRevisions(e.admin, dep.ID, deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]{})
	if err != nil || len(listed.Items) != 1 || listed.Items[0].CudaDevices != 1 {
		t.Fatalf("the search = %+v, %v, want 1 device", listed.Items, err)
	}

	// A revision stored before holds cuda.shares and no device count, and is read as it is.
	old := e.scan(t, `INSERT INTO deployment_revisions (deployment_id, revision_number, image_id, resource_group_id, cluster_mode, cluster_size, resource_opts, environ)
		SELECT deployment_id, 100, image_id, resource_group_id, cluster_mode, cluster_size, resource_opts, environ FROM deployment_revisions WHERE id = $1 RETURNING id`, first)
	e.exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') ON CONFLICT (slot_name) DO NOTHING`, session.SlotCudaShares)
	e.exec(t, `INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity)
		SELECT $1, id, 2 FROM resource_slot_types WHERE slot_name = $2`, old, session.SlotCudaShares)
	kept, err := e.store.GetRevision(e.admin, entity.NewFieldID[deployment.RevisionKind](old))
	if err != nil || kept.CudaDevices != 0 || slots(kept)[session.SlotCudaShares] != "2" {
		t.Fatalf("a revision stored before = %d devices, %v, %v, want cuda.shares 2 as stored", kept.CudaDevices, slots(kept), err)
	}
	e.exec(t, `DELETE FROM deployment_revisions WHERE id = $1`, old)

	add := func(request ...deployment.SlotInput) (deployment.Revision, error) {
		in := revisionOfPorts(image)
		in.Slots = request
		return e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: dep.ID, Revision: in}, deployment.ModelFile{})
	}
	for name, tc := range map[string]struct {
		request []deployment.SlotInput
		mem     string
		devices int32
	}{
		"shares":  {[]deployment.SlotInput{gpu(session.SlotCudaShares, "1.5")}, "1500", 0},
		"devices": {[]deployment.SlotInput{gpu(session.SlotCudaDevice, "2")}, "0", 2},
		"no GPU":  {[]deployment.SlotInput{gpu(session.SlotCudaDevice, "0")}, "0", 0},
	} {
		got, err := add(tc.request...)
		if err != nil || got.CudaDevices != tc.devices || slots(got)[session.SlotCudaMem] != tc.mem {
			t.Errorf("%s: %d devices, %v, %v, want %d and cuda.mem %q", name, got.CudaDevices, slots(got), err, tc.devices, tc.mem)
		}
	}
	_, err = add(gpu(session.SlotCudaDevice, "1"), gpu(session.SlotCudaShares, "1"))
	wantKind(t, err, errcode.InvalidInput)
	_, err = add(gpu(session.SlotCudaDevice, "0.5"))
	wantKind(t, err, errcode.InvalidInput)
}

// A model deployment takes no cuda.device as before.
func TestModelRevisionsTakeNoGPUInput(t *testing.T) {
	e := newEnv(t)
	in := e.modelInput(t)
	in.Revision.Slots = []deployment.SlotInput{{SlotName: session.SlotCudaShares, Quantity: "1"}}
	_, err := e.store.CreateModel(e.admin, in, deployment.ModelFile{})
	wantKind(t, err, errcode.InvalidInput)
}
