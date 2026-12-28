package deploymentstore_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// A revision that asks a required slot as 0 is not written. One written before the slot was
// required is read as before and is not activated.
func TestRevisionRefusesZeroOfARequiredSlot(t *testing.T) {
	e := newEnv(t)
	zero := []deployment.SlotInput{{SlotName: "cpu", Quantity: "0"}, {SlotName: "mem", Quantity: "1073741824"}}
	setRequired := func(required bool) {
		e.exec(t, `UPDATE resource_slot_types SET required = $1 WHERE slot_name IN ('cpu', 'mem')`, required)
	}
	setRequired(true)
	refused := func(err error) {
		t.Helper()
		wantKind(t, err, errcode.InvalidInput)
		if err == nil || !strings.Contains(err.Error(), "required resource slot cpu is requested as 0") {
			t.Fatalf("err = %v, want the required slot cpu named", err)
		}
	}
	in := deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group), Name: "web",
		Revision: revisionOfPorts(e.image(t)),
	}
	in.Revision.Slots = zero
	_, err := e.store.Create(e.admin, in, deployment.ModelFile{})
	refused(err)

	model := e.modelInput(t)
	model.Revision.Slots = zero
	_, err = e.store.CreateModel(e.admin, model, noFile())
	refused(err)

	in.Revision.Slots = nil
	got, err := e.store.Create(e.admin, in, deployment.ModelFile{})
	if err != nil {
		t.Fatal(err)
	}
	next := in.Revision
	next.Slots = zero
	add := func() (deployment.Revision, error) {
		return e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: got.ID, Revision: next}, deployment.ModelFile{})
	}
	_, err = add()
	refused(err)

	setRequired(false)
	stored, err := add()
	if err != nil {
		t.Fatal(err)
	}
	setRequired(true)
	read, err := e.store.GetRevision(e.admin, entity.NewFieldID[deployment.RevisionKind](stored.ID.UUID()))
	if err != nil || len(read.Slots) != 2 {
		t.Fatalf("the stored revision = %+v, %v", read.Slots, err)
	}
	_, err = e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: got.ID, RevisionID: stored.ID})
	refused(err)
}

// The served revision is activated again while another one is being deployed, though it was
// written before the slot was required. Another such revision is not.
func TestActivationGoesBackToTheServedRevisionThatRequestsZero(t *testing.T) {
	e := newEnv(t)
	setRequired := func(required bool) {
		e.exec(t, `UPDATE resource_slot_types SET required = $1 WHERE slot_name = 'cpu'`, required)
	}
	setRequired(false)
	in := deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group), Name: "web",
		Revision: revisionOfPorts(e.image(t)),
	}
	in.Revision.Slots = []deployment.SlotInput{{SlotName: "cpu", Quantity: "0"}}
	got, err := e.store.Create(e.admin, in, deployment.ModelFile{})
	if err != nil {
		t.Fatal(err)
	}
	served := e.scan(t, `SELECT target_revision_id FROM deployments WHERE id = $1`, got.ID.UUID())
	e.exec(t, `UPDATE replica_groups SET current_revision_id = $2 WHERE deployment_id = $1`, got.ID.UUID(), served)
	add := func(cpu string) deployment.Revision {
		next := in.Revision
		next.Slots = []deployment.SlotInput{{SlotName: "cpu", Quantity: cpu}}
		r, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: got.ID, Revision: next}, deployment.ModelFile{})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	other, next := add("0"), add("1")
	setRequired(true)

	activate := func(id uuid.UUID) error {
		_, err := e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: got.ID, RevisionID: entity.NewFieldID[deployment.RevisionKind](id)})
		return err
	}
	if err := activate(next.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	wantKind(t, activate(other.ID.UUID()), errcode.InvalidInput)
	if err := activate(served); err != nil {
		t.Fatalf("the activation of the served revision = %v, want it made", err)
	}
}

// A required slot that is not enabled is not judged. Where cuda.mem is required, the cuda.mem 0 of
// whole devices is taken and that of no GPU is refused.
func TestActivationTakesZeroThatIsNotJudged(t *testing.T) {
	e := newEnv(t)
	in := deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group), Name: "web",
		Revision: revisionOfPorts(e.image(t)),
	}
	got, err := e.store.Create(e.admin, in, deployment.ModelFile{})
	if err != nil {
		t.Fatal(err)
	}
	add := func(slots ...deployment.SlotInput) (deployment.Revision, error) {
		next := in.Revision
		next.Slots = slots
		return e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: got.ID, Revision: next}, deployment.ModelFile{})
	}
	activate := func(r deployment.Revision) error {
		_, err := e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: got.ID, RevisionID: entity.NewFieldID[deployment.RevisionKind](r.ID.UUID())})
		return err
	}
	e.exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('retired', 'count')`)
	e.exec(t, `UPDATE resource_slot_types SET required = true WHERE slot_name = 'cuda.mem'`)

	retired, err := add(deployment.SlotInput{SlotName: "retired", Quantity: "0"})
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE resource_slot_types SET required = true, enabled = false WHERE slot_name = 'retired'`)
	if err := activate(retired); err != nil {
		t.Fatalf("the activation of a disabled slot of 0 = %v, want it made", err)
	}
	_, err = add(deployment.SlotInput{SlotName: "cuda.device", Quantity: "0"})
	wantKind(t, err, errcode.InvalidInput)
	if err == nil || !strings.Contains(err.Error(), "required resource slot cuda.mem is requested as 0") {
		t.Fatalf("err = %v, want the required slot cuda.mem named", err)
	}
	gpu, err := add(deployment.SlotInput{SlotName: "cuda.device", Quantity: "1"})
	if err != nil {
		t.Fatalf("a device = %v, want it written", err)
	}
	if gpu.CudaDevices != 1 {
		t.Fatalf("devices = %d, want 1", gpu.CudaDevices)
	}
	if err := activate(gpu); err != nil {
		t.Fatalf("the activation of a device = %v, want it made", err)
	}
}

// Where cuda.mem is required, a GPU of 0 written beside other slots is refused, as in the session
// create, though the conversion drops it. It is taken beside a GPU above 0, and where cuda.mem is
// not required.
func TestRevisionRefusesAGPUOfZeroBesideOtherSlots(t *testing.T) {
	e := newEnv(t)
	in := deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group), Name: "web",
		Revision: revisionOfPorts(e.image(t)),
	}
	got, err := e.store.Create(e.admin, in, deployment.ModelFile{})
	if err != nil {
		t.Fatal(err)
	}
	add := func(gpu ...deployment.SlotInput) error {
		next := in.Revision
		next.Slots = append([]deployment.SlotInput{{SlotName: "cpu", Quantity: "1"}, {SlotName: "mem", Quantity: "1073741824"}}, gpu...)
		_, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: got.ID, Revision: next}, deployment.ModelFile{})
		return err
	}
	slot := func(name, quantity string) deployment.SlotInput {
		return deployment.SlotInput{SlotName: name, Quantity: quantity}
	}
	zeros := []deployment.SlotInput{slot("cuda.mem", "0"), slot("cuda.device", "0"), slot("cuda.shares", "0")}
	for _, zero := range zeros {
		if err := add(zero); err != nil {
			t.Fatalf("%s 0 that is not required = %v, want it written", zero.SlotName, err)
		}
	}
	e.exec(t, `UPDATE resource_slot_types SET required = true WHERE slot_name = 'cuda.mem'`)
	for _, zero := range zeros {
		err := add(zero)
		wantKind(t, err, errcode.InvalidInput)
		if err == nil || !strings.Contains(err.Error(), "required resource slot cuda.mem is requested as 0") {
			t.Fatalf("%s 0: err = %v, want the required slot cuda.mem named", zero.SlotName, err)
		}
	}
	for name, gpu := range map[string]deployment.SlotInput{"device": slot("cuda.device", "1"), "shares": slot("cuda.shares", "1")} {
		if err := add(gpu, slot("cuda.mem", "0")); err != nil {
			t.Fatalf("cuda.mem 0 beside a %s = %v, want it written", name, err)
		}
	}
}
