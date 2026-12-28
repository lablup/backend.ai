package resolver_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

type fakeModels struct {
	*fakeDeployments
	model    deployment.ModelDeployment
	revision deployment.ModelRevision
	inputs   []deployment.CreateInput

	added     []deployment.AddModelRevisionInput
	activated []deployment.ActivateModelInput
	updated   []deployment.ModelUpdateItem
	stopped   []deployment.BulkTerminateModelInput
	purged    []modeldeployment.ModelDeploymentID
}

func (f *fakeModels) CreateModel(_ context.Context, in deployment.CreateInput) (deployment.ModelDeployment, error) {
	f.inputs = append(f.inputs, in)
	return f.model, nil
}

func (f *fakeModels) GetModel(context.Context, modeldeployment.ModelDeploymentID) (deployment.ModelDeployment, error) {
	return f.model, nil
}

func (f *fakeModels) SearchModelRevisions(context.Context, modeldeployment.ModelDeploymentID, query.Page, query.Skip) (query.Result[deployment.ModelRevision], error) {
	return query.Result[deployment.ModelRevision]{Items: []deployment.ModelRevision{f.revision}, Total: 1}, nil
}

func (f *fakeModels) BulkGetModelRevision(context.Context, []deployment.ModelRevisionID) (query.Partial[deployment.ModelRevisionID, deployment.ModelRevision], error) {
	return query.Partial[deployment.ModelRevisionID, deployment.ModelRevision]{Successes: []deployment.ModelRevision{f.revision}}, nil
}

func (f *fakeModels) AddModelRevision(_ context.Context, in deployment.AddModelRevisionInput) (deployment.ModelRevision, error) {
	f.added = append(f.added, in)
	return deployment.ModelRevision{ModelDeploymentID: in.ModelDeploymentID, RevisionNumber: 2}, nil
}

func (f *fakeModels) ActivateModelRevision(_ context.Context, in deployment.ActivateModelInput) (deployment.ModelDeployment, error) {
	f.activated = append(f.activated, in)
	return f.model, nil
}

func (f *fakeModels) UpdateModel(_ context.Context, id modeldeployment.ModelDeploymentID, in deployment.ModelUpdateInput) (deployment.ModelDeployment, error) {
	f.updated = append(f.updated, deployment.ModelUpdateItem{ID: id, Input: in})
	return f.model, nil
}

func (f *fakeModels) PartialBulkUpdateModel(_ context.Context, items []deployment.ModelUpdateItem) (query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment], error) {
	f.updated = append(f.updated, items...)
	return f.failed(items[0].ID), nil
}

func (f *fakeModels) TerminateModel(_ context.Context, id modeldeployment.ModelDeploymentID, in deployment.TerminateInput) (deployment.ModelDeployment, error) {
	f.stopped = append(f.stopped, deployment.BulkTerminateModelInput{IDs: []modeldeployment.ModelDeploymentID{id}, Force: in.Force})
	return f.model, nil
}

func (f *fakeModels) PartialBulkTerminateModel(_ context.Context, in deployment.BulkTerminateModelInput) (query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment], error) {
	f.stopped = append(f.stopped, in)
	return f.failed(in.IDs[0]), nil
}

func (f *fakeModels) PurgeModel(_ context.Context, id modeldeployment.ModelDeploymentID) (deployment.ModelDeployment, error) {
	f.purged = append(f.purged, id)
	return f.model, nil
}

// failed is a bulk answer with the model deployment processed and id refused.
func (f *fakeModels) failed(id modeldeployment.ModelDeploymentID) query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment] {
	return query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment]{
		Successes: []deployment.ModelDeployment{f.model},
		Failed:    []query.Failure[modeldeployment.ModelDeploymentID]{{ID: id, Err: deployment.Conflict(errcode.Update, "refused")}},
	}
}

func TestCreateAndReadModelDeployment(t *testing.T) {
	ops := &fakeModels{fakeDeployments: newDeploymentFake()}
	current := entity.NewFieldID[deployment.ModelRevisionKind](uuid.Must(uuid.NewV7()))
	id := entity.NewID[modeldeployment.Kind](ops.row.ID.UUID())
	ops.model = deployment.ModelDeployment{ID: id, CurrentRevisionID: &current, CreatedAt: time.Unix(1, 0).UTC()}
	ops.revision = deployment.ModelRevision{ID: current, ModelDeploymentID: id, RevisionNumber: 1, CudaDevices: 1}
	res, err := resolver.New(domainapi.Stores{Domains: nilDomains{}, Registries: nilRegistries{}}, &historyapitest.Fake{})
	if err != nil {
		t.Fatal(err)
	}
	res.UseDeployments(ops)
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)

	const selection = `{ entityId deployment { name } currentRevision { revisionNumber cudaDevices } revisions { totalCount items { revisionNumber } } }`
	folder := uuid.Must(uuid.NewV7())
	created := postDeployment(t, h, `mutation($in: CreateModelDeploymentInput!) { createModelDeployment(input: $in) `+selection+` }`, map[string]any{"in": map[string]any{
		"projectId": uuid.Must(uuid.NewV7()), "resourceGroupId": uuid.Must(uuid.NewV7()), "name": "model",
		"initialRevision": map[string]any{"modelMountConfig": map[string]any{"vfolderId": folder}},
	}})
	if created["errors"] != nil || len(ops.inputs) != 1 || ops.inputs[0].Name != "model" {
		t.Fatalf("create = %v, inputs = %+v", created, ops.inputs)
	}
	if m := ops.inputs[0].Revision.ModelMount; m == nil || m.VFolderID.UUID() != folder {
		t.Fatalf("model mount = %+v", ops.inputs[0].Revision.ModelMount)
	}
	read := postDeployment(t, h, `query($id: UUID!) { modelDeployment(id: $id) `+selection+` }`, map[string]any{"id": ops.row.ID.UUID()})
	if read["errors"] != nil {
		t.Fatalf("read = %v", read)
	}
	got := read["data"].(map[string]any)["modelDeployment"].(map[string]any)
	if got["entityId"] != ops.row.ID.String() || got["deployment"].(map[string]any)["name"] != "web" ||
		got["currentRevision"].(map[string]any)["revisionNumber"] != float64(1) || got["currentRevision"].(map[string]any)["cudaDevices"] != float64(1) || got["revisions"].(map[string]any)["totalCount"] != float64(1) {
		t.Fatalf("model deployment = %v", got)
	}
}

func TestModelDeploymentChanges(t *testing.T) {
	ops := &fakeModels{fakeDeployments: newDeploymentFake()}
	id, revision, folder := ops.row.ID.UUID(), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	ops.model = deployment.ModelDeployment{ID: entity.NewID[modeldeployment.Kind](id), CreatedAt: time.Unix(1, 0).UTC()}
	res, err := resolver.New(domainapi.Stores{Domains: nilDomains{}, Registries: nilRegistries{}}, &historyapitest.Fake{})
	if err != nil {
		t.Fatal(err)
	}
	res.UseDeployments(ops)
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)
	call := func(q string, vars map[string]any) map[string]any {
		t.Helper()
		got := postDeployment(t, h, q, vars)
		if got["errors"] != nil {
			t.Fatalf("%s = %v", q, got["errors"])
		}
		return got["data"].(map[string]any)
	}
	bulkFailed := func(got map[string]any, field string) {
		t.Helper()
		failed := got[field].(map[string]any)["failed"].([]any)
		if len(failed) != 1 || failed[0].(map[string]any)["message"] != "refused" {
			t.Fatalf("%s = %v", field, got)
		}
	}

	preset, variant := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	image, extra, value := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	mode, size, permission := deployment.ClusterMultiNode, int32(2), deployment.MountReadWrite
	text := func(s string) *string { return &s }
	presetID, variantID := entity.NewID[entity.DeploymentPresetKind](preset), entity.NewID[entity.RuntimeVariantKind](variant)
	imageID := entity.NewID[entity.ImageKind](image)
	want := deployment.RevisionInput{
		PresetID: &presetID, RuntimeVariantID: &variantID, ImageID: &imageID, ClusterMode: &mode, ClusterSize: &size,
		Slots:        []deployment.SlotInput{{SlotName: "cpu", Quantity: "1"}},
		ResourceOpts: json.RawMessage(`{"shmem":"64m"}`), Environ: json.RawMessage(`{"A":"1"}`),
		PresetValues: []deployment.PresetValueInput{{RuntimeVariantPresetID: entity.NewID[entity.RuntimeVariantPresetKind](value), Value: "v"}},
		ModelMount: &deployment.ModelMountInput{
			VFolderID: entity.NewID[entity.VFolderKind](folder), Destination: text("/models"), Subpath: text("sub"),
			Permission: &permission, DefinitionPath: text("m.yaml"),
		},
		ModelDefinition: json.RawMessage(`{"models":[]}`),
		Mounts: []deployment.MountInput{{
			VFolderID: entity.NewID[entity.VFolderKind](extra), Destination: text("/data"), Permission: &permission, Subpath: text("d"),
		}},
		Activate: true,
	}
	call(`mutation($id: UUID!, $in: AddModelRevisionInput!) { addModelRevision(modelDeploymentId: $id, input: $in) { revisionNumber } }`,
		map[string]any{"id": id, "in": map[string]any{
			"revisionPresetId": preset, "runtimeVariantId": variant, "imageId": image, "clusterMode": "MULTI_NODE", "clusterSize": 2,
			"resourceSlots": []any{map[string]any{"slotName": "cpu", "quantity": "1"}}, "resourceOpts": map[string]any{"shmem": "64m"},
			"environ": map[string]any{"A": "1"}, "presetValues": []any{map[string]any{"runtimeVariantPresetId": value, "value": "v"}},
			"modelMountConfig": map[string]any{"vfolderId": folder, "mountDestination": "/models", "subpath": "sub", "permission": "READ_WRITE", "definitionPath": "m.yaml"},
			"modelDefinition":  map[string]any{"models": []any{}},
			"mounts":           []any{map[string]any{"vfolderId": extra, "mountDestination": "/data", "mountPermission": "READ_WRITE", "subpath": "d"}},
			"activate":         true,
		}})
	if got := ops.added[0]; got.ModelDeploymentID.UUID() != id || !reflect.DeepEqual(got.Revision, want) {
		t.Fatalf("add = %+v", got)
	}
	call(`mutation($id: UUID!, $in: ActivateModelRevisionInput!) { activateModelRevision(modelDeploymentId: $id, input: $in) { entityId } }`,
		map[string]any{"id": id, "in": map[string]any{"revisionId": revision}})
	if in := ops.activated[0]; in.ModelDeploymentID.UUID() != id || in.RevisionID.UUID() != revision {
		t.Fatalf("activate = %+v", in)
	}
	call(`mutation($id: UUID!, $in: UpdateModelDeploymentInput!) { updateModelDeployment(id: $id, input: $in) { entityId } }`,
		map[string]any{"id": id, "in": map[string]any{
			"name": "new", "strategy": "blue_green", "strategySettings": map[string]any{"auto_promote": true},
			"revisionHistoryLimit": 3, "deployingTimeoutSeconds": 60,
		}})
	in := ops.updated[0].Input
	name, _ := in.Name.Get()
	strategy, _ := in.Strategy.Get()
	settings, _ := in.StrategySettings.Get()
	limit, _ := in.RevisionHistoryLimit.Get()
	timeout, _ := in.DeployingTimeoutSecs.Get()
	if ops.updated[0].ID.UUID() != id || name != "new" || strategy != "blue_green" || string(settings) != `{"auto_promote":true}` || limit != 3 || timeout != 60 {
		t.Fatalf("update = %+v", ops.updated[0])
	}
	bulkFailed(call(`mutation($in: PartialBulkUpdateModelDeploymentInput!) { partialBulkUpdateModelDeployment(input: $in) { failed { message } } }`,
		map[string]any{"in": map[string]any{"items": []any{map[string]any{"id": id, "input": map[string]any{"name": "new"}}}}}), "partialBulkUpdateModelDeployment")
	call(`mutation($id: UUID!) { terminateModelDeployment(id: $id, input: {force: true}) { entityId } }`, map[string]any{"id": id})
	if !ops.stopped[0].Force || ops.stopped[0].IDs[0].UUID() != id {
		t.Fatalf("terminate = %+v", ops.stopped)
	}
	bulkFailed(call(`mutation($in: PartialBulkTerminateModelDeploymentInput!) { partialBulkTerminateModelDeployment(input: $in) { failed { message } } }`,
		map[string]any{"in": map[string]any{"ids": []any{id}, "force": true}}), "partialBulkTerminateModelDeployment")
	if !ops.stopped[1].Force {
		t.Fatalf("bulk terminate = %+v", ops.stopped)
	}
	call(`mutation($id: UUID!) { purgeModelDeployment(id: $id) { entityId } }`, map[string]any{"id": id})
	if len(ops.purged) != 1 || ops.purged[0].UUID() != id {
		t.Fatalf("purge = %+v", ops.purged)
	}
}
