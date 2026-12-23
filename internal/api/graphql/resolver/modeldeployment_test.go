package resolver_test

import (
	"context"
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
	"github.com/lablup/backend.ai/internal/domain/query"
)

type fakeModels struct {
	*fakeDeployments
	model    deployment.ModelDeployment
	revision deployment.ModelRevision
	inputs   []deployment.CreateInput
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

func TestCreateAndReadModelDeployment(t *testing.T) {
	ops := &fakeModels{fakeDeployments: newDeploymentFake()}
	current := entity.NewFieldID[deployment.ModelRevisionKind](uuid.Must(uuid.NewV7()))
	id := entity.NewID[modeldeployment.Kind](ops.row.ID.UUID())
	ops.model = deployment.ModelDeployment{ID: id, CurrentRevisionID: &current, CreatedAt: time.Unix(1, 0).UTC()}
	ops.revision = deployment.ModelRevision{ID: current, ModelDeploymentID: id, RevisionNumber: 1}
	res, err := resolver.New(domainapi.Stores{Domains: nilDomains{}, Registries: nilRegistries{}}, &historyapitest.Fake{})
	if err != nil {
		t.Fatal(err)
	}
	res.UseDeployments(ops)
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)

	const selection = `{ entityId deployment { name } currentRevision { revisionNumber } revisions { totalCount items { revisionNumber } } }`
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
		got["currentRevision"].(map[string]any)["revisionNumber"] != float64(1) || got["revisions"].(map[string]any)["totalCount"] != float64(1) {
		t.Fatalf("model deployment = %v", got)
	}
}
