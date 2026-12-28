package deploymentstore_test

import (
	"strings"
	"testing"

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
