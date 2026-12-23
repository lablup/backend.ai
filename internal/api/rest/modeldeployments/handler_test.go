package modeldeploymentsrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	"github.com/lablup/backend.ai/internal/domain/query"
)

type fakeModels struct {
	deploymentapi.Models
	model  deployment.ModelDeployment
	inputs []deployment.CreateInput
}

func (f *fakeModels) CreateModel(_ context.Context, in deployment.CreateInput) (deployment.ModelDeployment, error) {
	f.inputs = append(f.inputs, in)
	return f.model, nil
}

func (f *fakeModels) GetModel(context.Context, modeldeployment.ModelDeploymentID) (deployment.ModelDeployment, error) {
	return f.model, nil
}

func (f *fakeModels) SearchModelRevisions(context.Context, modeldeployment.ModelDeploymentID, query.Page, query.Skip) (query.Result[deployment.ModelRevision], error) {
	revision := deployment.ModelRevision{ModelDeploymentID: f.model.ID, RevisionNumber: 1}
	return query.Result[deployment.ModelRevision]{Items: []deployment.ModelRevision{revision}, Total: 1}, nil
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
	modeldeploymentsrest.Mount(mux, "/api", ops, validate.New())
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
	if status != http.StatusOK || !strings.Contains(got, `"revision_number":1`) || !strings.Contains(got, `"total_count":1`) {
		t.Fatalf("revisions = %d %s", status, got)
	}
}
