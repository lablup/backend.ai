package deploymentstore_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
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

// A model revision converts the GPU input as a deployment revision does, and a GPU of the request
// replaces the GPU of the preset.
func TestModelRevisionsConvertTheGPUInput(t *testing.T) {
	e := newEnv(t)
	e.exec(t, `UPDATE scheduling_profiles SET cuda_share_unit_memory = 1000 WHERE id = (SELECT scheduling_profile_id FROM resource_groups WHERE id = $1)`, e.group)
	gpu := func(name, quantity string) deployment.SlotInput {
		return deployment.SlotInput{SlotName: name, Quantity: quantity}
	}
	quantities := func(list []deployment.SlotQuantity) map[string]string {
		out := map[string]string{}
		for _, s := range list {
			out[s.SlotName] = strings.TrimSuffix(s.Quantity, ".000000")
		}
		return out
	}
	// The preset asks for memory and for a slot whose type is disabled afterwards.
	e.exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'bytes') ON CONFLICT (slot_name) DO NOTHING`, session.SlotCudaMem)
	old := "test.old" + suffix()
	e.exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count')`, old)
	in := e.modelInput(t)
	preset := e.scan(t, `INSERT INTO deployment_revision_presets (runtime_variant_id, name, rank, image_id, resource_opts)
		VALUES ($1, 'gpu', 1, $2, '{}') RETURNING id`, e.variant, in.Revision.ImageID.UUID())
	e.exec(t, `INSERT INTO deployment_revision_preset_resource_slots (deployment_revision_preset_id, resource_slot_type_id, quantity)
		SELECT $1, id, CASE slot_name WHEN $2 THEN 5000 ELSE 2 END FROM resource_slot_types WHERE slot_name IN ($2, $3)`,
		preset, session.SlotCudaMem, old)
	e.exec(t, `UPDATE resource_slot_types SET enabled = false WHERE slot_name = $1`, old)
	presetID := entity.NewID[entity.DeploymentPresetKind](preset)
	in.Revision.PresetID = &presetID
	in.Revision.Slots = []deployment.SlotInput{gpu(session.SlotCudaDevice, "1")}
	created, err := e.store.CreateModel(e.admin, in, noFile())
	if err != nil {
		t.Fatal(err)
	}

	latest := func() deployment.ModelRevision {
		t.Helper()
		page, err := e.store.SearchModelRevisions(e.admin, created.ID, query.Page{}, query.Skip{})
		if err != nil || len(page.Items) == 0 {
			t.Fatalf("model revisions = %+v, %v", page, err)
		}
		return page.Items[0]
	}
	check := func(name, mem string, devices int32) {
		t.Helper()
		m := latest()
		got := quantities(m.Slots)
		if m.CudaDevices != devices || got[session.SlotCudaMem] != mem || got[old] != "2" {
			t.Errorf("%s: the model revision = %d devices, %v, want %d, cuda.mem %q and %s 2", name, m.CudaDevices, got, devices, mem, old)
		}
		rev, err := e.store.GetRevision(e.admin, *m.DeploymentRevisionID)
		if err != nil || rev.CudaDevices != devices || quantities(rev.Slots)[session.SlotCudaMem] != mem {
			t.Errorf("%s: the deployment revision = %d devices, %v, %v, want %d and cuda.mem %q", name, rev.CudaDevices, quantities(rev.Slots), err, devices, mem)
		}
	}
	check("devices over the memory of the preset", "0", 1)

	add := func(request ...deployment.SlotInput) error {
		rev := in.Revision
		rev.Slots = request
		_, err := e.store.AddModelRevision(e.admin, deployment.AddModelRevisionInput{ModelDeploymentID: created.ID, Revision: rev}, noFile())
		return err
	}
	for _, tc := range []struct {
		name    string
		request []deployment.SlotInput
		mem     string
		devices int32
	}{
		{"shares", []deployment.SlotInput{gpu(session.SlotCudaShares, "1.5")}, "1500", 0},
		{"no request", nil, "5000", 0},
		{"no GPU", []deployment.SlotInput{gpu(session.SlotCudaDevice, "0")}, "", 0},
	} {
		if err := add(tc.request...); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		check(tc.name, tc.mem, tc.devices)
	}
	wantKind(t, add(gpu(session.SlotCudaDevice, "1"), gpu(session.SlotCudaMem, "1")), errcode.InvalidInput)

	// A GPU of 0 and nothing else keeps cuda.mem 0, so that the replicas take no session profile.
	alone := e.modelInput(t)
	alone.Name = "none"
	alone.Revision.Slots = []deployment.SlotInput{gpu(session.SlotCudaDevice, "0")}
	if created, err = e.store.CreateModel(e.admin, alone, noFile()); err != nil {
		t.Fatal(err)
	}
	if m := latest(); m.CudaDevices != 0 || quantities(m.Slots)[session.SlotCudaMem] != "0" || len(m.Slots) != 1 {
		t.Errorf("a GPU of 0 = %d devices, %v, want cuda.mem 0 alone", m.CudaDevices, m.Slots)
	}
}

// Where cuda.mem is required, a model deployment and a component of a deployment group refuse a
// GPU of 0 written beside other slots, and take devices, the GPU of a preset and no GPU.
func TestModelAndGroupRevisionsJudgeAGPUOfZero(t *testing.T) {
	e := newEnv(t)
	gpu := func(name, quantity string) deployment.SlotInput {
		return deployment.SlotInput{SlotName: name, Quantity: quantity}
	}
	base := []deployment.SlotInput{gpu("cpu", "1"), gpu("mem", "1073741824")}
	with := func(slots ...deployment.SlotInput) []deployment.SlotInput {
		return append(slices.Clone(base), slots...)
	}
	e.exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'bytes') ON CONFLICT (slot_name) DO NOTHING`, session.SlotCudaMem)
	e.exec(t, `UPDATE resource_slot_types SET required = true WHERE slot_name = $1`, session.SlotCudaMem)
	made, err := e.store.CreateModel(e.admin, e.modelInput(t), noFile())
	if err != nil {
		t.Fatalf("no GPU = %v, want it written", err)
	}
	add := func(in deployment.RevisionInput) (deployment.ModelRevision, error) {
		return e.store.AddModelRevision(e.admin, deployment.AddModelRevisionInput{ModelDeploymentID: made.ID, Revision: in}, noFile())
	}
	group := func(slots []deployment.SlotInput) error {
		model, web := e.modelComponent(t, "model"), e.plainComponent(t, "web", nil)
		model.Create.Revision.Slots, web.Create.Revision.Slots = slots, slots
		_, err := e.store.CreateDeploymentGroup(e.admin, e.groupOf(t, "g"+suffix(), model, web), modelFiles("model"))
		return err
	}
	component := func(c deployment.DeploymentGroupComponentInput, slots []deployment.SlotInput) error {
		c.Create.Revision.Slots = slots
		_, err := e.store.CreateDeploymentGroup(e.admin, e.groupOf(t, "g"+suffix(), c), modelFiles(c.Name))
		return err
	}
	in := e.modelInput(t).Revision
	for _, zero := range []deployment.SlotInput{gpu(session.SlotCudaMem, "0"), gpu(session.SlotCudaDevice, "0"), gpu(session.SlotCudaShares, "0")} {
		create := e.modelInput(t)
		create.Name, create.Revision.Slots = "zero"+suffix(), with(zero)
		_, err := e.store.CreateModel(e.admin, create, noFile())
		wantKind(t, err, errcode.InvalidInput)
		in.Slots = with(zero)
		_, err = add(in)
		wantKind(t, err, errcode.InvalidInput)
		wantKind(t, component(e.modelComponent(t, "model"), with(zero)), errcode.InvalidInput)
		wantKind(t, component(e.plainComponent(t, "web", nil), with(zero)), errcode.InvalidInput)
	}

	in.Slots, in.Activate = with(gpu(session.SlotCudaDevice, "1")), true
	device, err := add(in)
	if err != nil || device.CudaDevices != 1 {
		t.Fatalf("a device = %d devices, %v, want 1 written and activated", device.CudaDevices, err)
	}
	if _, err := e.store.ActivateModelRevision(e.admin, deployment.ActivateModelInput{ModelDeploymentID: made.ID, RevisionID: device.ID}); err != nil {
		t.Fatalf("the activation of a device = %v, want it made", err)
	}
	if err := group(with(gpu(session.SlotCudaDevice, "1"))); err != nil {
		t.Fatalf("a group with a device = %v, want it made", err)
	}
	if err := group(base); err != nil {
		t.Fatalf("a group with no GPU = %v, want it made", err)
	}

	preset := e.scan(t, `INSERT INTO deployment_revision_presets (runtime_variant_id, name, rank, image_id, resource_opts)
		VALUES ($1, 'gpu', 1, $2, '{}') RETURNING id`, e.variant, in.ImageID.UUID())
	e.exec(t, `INSERT INTO deployment_revision_preset_resource_slots (deployment_revision_preset_id, resource_slot_type_id, quantity)
		SELECT $1, id, 5000 FROM resource_slot_types WHERE slot_name = $2`, preset, session.SlotCudaMem)
	id := entity.NewID[entity.DeploymentPresetKind](preset)
	in.PresetID, in.Slots, in.Activate = &id, base, false
	if _, err := add(in); err != nil {
		t.Fatalf("the GPU of the preset = %v, want it written", err)
	}

	// The preset keeps its cuda.mem of a disabled type, and a cuda.mem the conversion makes
	// needs an enabled one.
	e.exec(t, `UPDATE resource_slot_types SET enabled = false WHERE slot_name = $1`, session.SlotCudaMem)
	if _, err := add(in); err != nil {
		t.Fatalf("the disabled slot of the preset = %v, want it kept", err)
	}
	for _, request := range []deployment.SlotInput{gpu(session.SlotCudaDevice, "1"), gpu(session.SlotCudaShares, "1")} {
		in.Slots = []deployment.SlotInput{request}
		_, err := add(in)
		wantKind(t, err, errcode.InvalidInput)
	}
}
