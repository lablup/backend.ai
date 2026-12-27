package deploymentstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	devicemodeldomain "github.com/lablup/backend.ai/internal/domain/devicemodel"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/api/devicemodel/devicemodelstoretest"
)

// A component waiting for another one is made with the device model its model is merged into,
// and a model only a waiting component names is not purged.
func TestWaitingComponentFollowsTheMergeOfItsDeviceModel(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	agent := e.scan(t, `INSERT INTO agents (name, resource_group_id, version, architecture)
		VALUES ('gpu-agent', $1, '1', 'x86_64') RETURNING id`, e.group)
	source, target := e.deviceModel(t, agent), e.deviceModel(t, agent)
	web := e.plainComponent(t, "web", nil, "db")
	web.Create.Revision.DeviceModelID = &source
	web.Create.Revision.Slots = []deployment.SlotInput{e.gpuSlot(t)}
	id := e.createGroup(t, e.groupOf(t, "svc", e.plainComponent(t, "db", []int32{8000}), web), nil).ID
	w.pass(t)
	w.check(t, w.components(t, id), "db:created+ web:waiting", "before the merge")

	models := devicemodelstoretest.New(t, e.pool)
	wantPurge := func(id devicemodelentity.DeviceModelID) {
		t.Helper()
		// The devices of the model go first, so that only the revisions and the component are left.
		e.exec(t, `DELETE FROM agent_devices WHERE device_model_id = $1`, id.UUID())
		_, err := models.Purge(e.admin, id)
		wantKind(t, err, errcode.Conflict)
	}
	if _, err := models.Merge(e.admin, devicemodeldomain.MergeInput{SourceID: source, TargetID: target}); err != nil {
		t.Fatal(err)
	}
	wantPurge(target)
	e.deviceModelDevice(t, target, agent)

	w.serve(t, id, "db", "http://db")
	w.pass(t)
	w.check(t, w.components(t, id), "db:created+ web:created+", "after the merge")
	w.check(t, w.componentText(t, id, "web", "(SELECT v.device_model_id FROM deployment_revisions v WHERE v.deployment_id = d.id)"),
		target.UUID().String(), "device model of the revision")
}
