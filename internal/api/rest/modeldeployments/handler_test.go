package modeldeploymentsrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	modeldeploymentsrest "github.com/lablup/backend.ai/internal/api/rest/modeldeployments"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

type fakeModels struct {
	deploymentapi.Models
	model  deployment.ModelDeployment
	inputs []deployment.CreateInput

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
	revision := deployment.ModelRevision{ModelDeploymentID: f.model.ID, RevisionNumber: 1, CudaDevices: 1}
	return query.Result[deployment.ModelRevision]{Items: []deployment.ModelRevision{revision}, Total: 1}, nil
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

func do(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var out json.RawMessage
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(out)
}

func TestCreateAndReadModelDeployment(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	ops := &fakeModels{model: deployment.ModelDeployment{ID: entity.NewID[modeldeployment.Kind](id), CreatedAt: time.Unix(1, 0).UTC()}}
	mux := http.NewServeMux()
	modeldeploymentsrest.Mount(mux, "/api", modeldeploymentsrest.Stores{Deployments: ops}, validate.New())
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	base := srv.URL + "/api/v2/model-deployments"
	project, group, folder := uuid.Must(uuid.NewV7()).String(), uuid.Must(uuid.NewV7()).String(), uuid.Must(uuid.NewV7())

	status, got := do(t, http.MethodPost, base, `{"project_id":"`+project+`","resource_group_id":"`+group+`","name":"model",
		"initial_revision":{"model_mount_config":{"vfolder_id":"`+folder.String()+`"}}}`)
	if status != http.StatusCreated || !strings.Contains(got, id.String()) || len(ops.inputs) != 1 {
		t.Fatalf("create = %d %s", status, got)
	}
	if m := ops.inputs[0].Revision.ModelMount; ops.inputs[0].Name != "model" || m == nil || m.VFolderID.UUID() != folder {
		t.Fatalf("input = %+v", ops.inputs[0])
	}
	if status, got = do(t, http.MethodGet, base+"/"+id.String(), ""); status != http.StatusOK || !strings.Contains(got, id.String()) {
		t.Fatalf("get = %d %s", status, got)
	}
	status, got = do(t, http.MethodPost, base+"/"+id.String()+"/revisions/search", `{}`)
	if status != http.StatusOK || !strings.Contains(got, `"revision_number":1`) || !strings.Contains(got, `"cuda_devices":1`) || !strings.Contains(got, `"total_count":1`) {
		t.Fatalf("revisions = %d %s", status, got)
	}
}

func TestModelDeploymentChanges(t *testing.T) {
	id, revision, folder := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	ops := &fakeModels{model: deployment.ModelDeployment{ID: entity.NewID[modeldeployment.Kind](id), CreatedAt: time.Unix(1, 0).UTC()}}
	mux := http.NewServeMux()
	modeldeploymentsrest.Mount(mux, "/api", modeldeploymentsrest.Stores{Deployments: ops}, validate.New())
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	base := srv.URL + "/api/v2/model-deployments"
	one := base + "/" + id.String()
	call := func(method, url, body string, want int) string {
		t.Helper()
		status, got := do(t, method, url, body)
		if status != want {
			t.Fatalf("%s %s = %d %s", method, url, status, got)
		}
		return got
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
	body := `{"revision_preset_id":"` + preset.String() + `","runtime_variant_id":"` + variant.String() + `","image_id":"` + image.String() + `",
		"cluster_mode":"MULTI_NODE","cluster_size":2,"resource_slots":[{"slot_name":"cpu","quantity":"1"}],"resource_opts":{"shmem":"64m"},
		"environ":{"A":"1"},"preset_values":[{"runtime_variant_preset_id":"` + value.String() + `","value":"v"}],
		"model_mount_config":{"vfolder_id":"` + folder.String() + `","mount_destination":"/models","subpath":"sub","permission":"read_write","definition_path":"m.yaml"},
		"model_definition":{"models":[]},
		"mounts":[{"vfolder_id":"` + extra.String() + `","mount_destination":"/data","mount_permission":"read_write","subpath":"d"}],
		"activate":true}`
	call(http.MethodPost, one+"/revisions", body, http.StatusCreated)
	if got := ops.added[0]; got.ModelDeploymentID.UUID() != id || !reflect.DeepEqual(got.Revision, want) {
		t.Fatalf("add = %+v", got)
	}
	call(http.MethodPost, one+"/activate-revision", `{"revision_id":"`+revision.String()+`"}`, http.StatusAccepted)
	if in := ops.activated[0]; in.ModelDeploymentID.UUID() != id || in.RevisionID.UUID() != revision {
		t.Fatalf("activate = %+v", in)
	}
	const update = `{"name":"new","strategy":"blue_green","strategy_settings":{"auto_promote":true},"revision_history_limit":3,"deploying_timeout_seconds":60}`
	call(http.MethodPatch, one, update, http.StatusOK)
	in := ops.updated[0].Input
	name, _ := in.Name.Get()
	strategy, _ := in.Strategy.Get()
	settings, _ := in.StrategySettings.Get()
	limit, _ := in.RevisionHistoryLimit.Get()
	timeout, _ := in.DeployingTimeoutSecs.Get()
	if ops.updated[0].ID.UUID() != id || name != "new" || strategy != "blue_green" || string(settings) != `{"auto_promote":true}` || limit != 3 || timeout != 60 {
		t.Fatalf("update = %+v", ops.updated[0])
	}
	got := call(http.MethodPost, base+"/partial-bulk-update", `{"items":[{"id":"`+id.String()+`","input":{"name":"new"}}]}`, http.StatusOK)
	if !strings.Contains(got, `"failed":[{`) || !strings.Contains(got, `"message":"refused"`) {
		t.Fatalf("bulk update = %s", got)
	}
	call(http.MethodPost, one+"/terminate", `{"force":true}`, http.StatusAccepted)
	if !ops.stopped[0].Force || ops.stopped[0].IDs[0].UUID() != id {
		t.Fatalf("terminate = %+v", ops.stopped)
	}
	got = call(http.MethodPost, base+"/partial-bulk-terminate", `{"ids":["`+id.String()+`"],"force":true}`, http.StatusAccepted)
	if !ops.stopped[1].Force || !strings.Contains(got, `"message":"refused"`) {
		t.Fatalf("bulk terminate = %s %+v", got, ops.stopped)
	}
	call(http.MethodPost, one+"/purge", "", http.StatusOK)
	if len(ops.purged) != 1 || ops.purged[0].UUID() != id {
		t.Fatalf("purge = %+v", ops.purged)
	}
}
