package resolver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// fakeDeployments answers the deployment operations from memory and records the inputs.
type fakeDeployments struct {
	deploymentapi.Ops
	row     deployment.Deployment
	updated []deployment.UpdateItem
	search  []deployment.SearchInput
	stopped []deployment.BulkTerminateInput
	purged  []entity.DeploymentID
	created []deployment.RevisionInput
}

func (f *fakeDeployments) Get(_ context.Context, id entity.DeploymentID) (deployment.Deployment, error) {
	if id != f.row.ID {
		return deployment.Deployment{}, errcode.NewEntity(deployment.Type(), errcode.Read, errcode.NotFound)
	}
	return f.row, nil
}

func (f *fakeDeployments) BulkGet(_ context.Context, ids []entity.DeploymentID) (query.Partial[entity.DeploymentID, deployment.Deployment], error) {
	var out query.Partial[entity.DeploymentID, deployment.Deployment]
	for _, id := range ids {
		if id == f.row.ID {
			out.Successes = append(out.Successes, f.row)
		}
	}
	return out, nil
}

func (f *fakeDeployments) Update(_ context.Context, id entity.DeploymentID, in deployment.UpdateInput) (deployment.Deployment, error) {
	f.updated = append(f.updated, deployment.UpdateItem{ID: id, Input: in})
	return f.row, nil
}

func (f *fakeDeployments) Purge(_ context.Context, id entity.DeploymentID) (deployment.Deployment, error) {
	f.purged = append(f.purged, id)
	return f.row, nil
}

func (f *fakeDeployments) Terminate(_ context.Context, id entity.DeploymentID, in deployment.TerminateInput) (deployment.Deployment, error) {
	f.stopped = append(f.stopped, deployment.BulkTerminateInput{IDs: []entity.DeploymentID{id}, Force: in.Force})
	d := f.row
	d.DesiredState = deployment.DesiredTerminated
	return d, nil
}

func (f *fakeDeployments) GlobalSearch(_ context.Context, in deployment.SearchInput) (query.Result[deployment.Deployment], error) {
	f.search = append(f.search, in)
	return query.Result[deployment.Deployment]{Items: []deployment.Deployment{f.row}, Total: 1}, nil
}

func newDeploymentFake() *fakeDeployments {
	return &fakeDeployments{row: deployment.Deployment{
		ID:                   entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7())),
		Name:                 "web",
		Tags:                 []string{"a"},
		DesiredState:         deployment.DesiredReady,
		State:                deployment.StateRollingBack,
		ReplicaCount:         2,
		Strategy:             "rolling",
		StrategySettings:     []byte(`{}`),
		RevisionHistoryLimit: 10,
		DeployingTimeoutSecs: 7200,
		AgentSelectionPolicy: deployment.AgentSelectionPreferred,
		CreatedAt:            time.Unix(1, 0).UTC(),
		UpdatedAt:            time.Unix(2, 0).UTC(),
	}}
}

func deploymentHandler(t *testing.T, ops deploymentapi.Ops) http.Handler {
	t.Helper()
	res, err := resolver.New(domainapi.Stores{Domains: nilDomains{}, Registries: nilRegistries{}}, &historyapitest.Fake{})
	if err != nil {
		t.Fatal(err)
	}
	res.UseDeployments(ops)
	return resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)
}

type nilDomains struct{ domainapi.Ops }

type nilRegistries struct{ domainapi.RegistryOps }

func postDeployment(t *testing.T, h http.Handler, q string, vars map[string]any) map[string]any {
	t.Helper()
	body, err := json.Marshal(map[string]any{"query": q, "variables": vars})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	return out
}

func TestDeploymentQuery(t *testing.T) {
	ops := newDeploymentFake()
	h := deploymentHandler(t, ops)
	out := postDeployment(t, h, `query($id: UUID!) { deployment(id: $id) { name state desiredState replicaCount agentSelectionPolicy tags } }`,
		map[string]any{"id": ops.row.ID.String()})
	if out["errors"] != nil {
		t.Fatalf("errors: %v", out["errors"])
	}
	got := out["data"].(map[string]any)["deployment"].(map[string]any)
	if got["name"] != "web" || got["state"] != "ROLLING_BACK" || got["desiredState"] != "READY" || got["agentSelectionPolicy"] != "PREFERRED" {
		t.Fatalf("deployment = %v", got)
	}
	out = postDeployment(t, h, `query($id: UUID!) { deployment(id: $id) { name } }`, map[string]any{"id": uuid.Must(uuid.NewV7()).String()})
	if out["errors"] == nil {
		t.Fatal("a missing deployment is an error")
	}
}

func TestAdminDeploymentsAppliesTheFilterAndTheOrder(t *testing.T) {
	ops := newDeploymentFake()
	h := deploymentHandler(t, ops)
	out := postDeployment(t, h, `{ adminDeployments(filter: {tags: {equals: "a"}, replicaCount: {equals: 2}, replicas: {exists: true}}) { totalCount } }`, nil)
	if out["errors"] != nil {
		t.Fatalf("errors: %v", out["errors"])
	}
	if f := ops.search[0].Filter; f.Tags == nil || f.ReplicaCount == nil || f.Replicas == nil || f.Replicas.Exists == nil || !*f.Replicas.Exists {
		t.Fatalf("filter = %+v, want the tags, the replica count and the replicas relation", f)
	}
	ops.search = nil
	out = postDeployment(t, h, `{ adminDeployments(filter: {name: {equals: "web"}, state: {in: [READY, DEPLOYING]}}, orderBy: [{name: ASC}], limit: 5) { totalCount items { name } } }`, nil)
	if out["errors"] != nil {
		t.Fatalf("errors: %v", out["errors"])
	}
	in := ops.search[0]
	if in.Filter.Name == nil || *in.Filter.Name.Equals != "web" || len(in.Filter.State.In) != 2 || in.Filter.State.In[0] != deployment.StateReady {
		t.Fatalf("filter = %+v", in.Filter)
	}
	if len(in.Order) != 1 || in.Order[0].Field != deployment.OrderName || *in.Page.Limit != 5 {
		t.Fatalf("order, page = %+v %+v", in.Order, in.Page)
	}
}

func TestUpdateDeploymentInput(t *testing.T) {
	ops := newDeploymentFake()
	h := deploymentHandler(t, ops)
	out := postDeployment(t, h, `mutation($id: UUID!) { updateDeployment(id: $id, input: {replicaCount: 3, strategy: "canary", strategySettings: {step_weight: 10}, agentSelectionPolicy: STRICT}) { name } }`,
		map[string]any{"id": ops.row.ID.String()})
	if out["errors"] != nil {
		t.Fatalf("errors: %v", out["errors"])
	}
	in := ops.updated[0].Input
	if n, _ := in.ReplicaCount.Get(); n != 3 {
		t.Fatalf("replica count = %d", n)
	}
	if p, _ := in.AgentSelectionPolicy.Get(); p != deployment.AgentSelectionStrict {
		t.Fatalf("policy = %q", p)
	}
	if s, _ := in.StrategySettings.Get(); string(s) != `{"step_weight":10}` {
		t.Fatalf("settings = %s", s)
	}
	if !in.Name.IsOmitted() {
		t.Fatal("name is left out")
	}
}

func TestTerminateDeploymentInput(t *testing.T) {
	ops := newDeploymentFake()
	h := deploymentHandler(t, ops)
	out := postDeployment(t, h, `mutation($id: UUID!) { terminateDeployment(id: $id, input: {force: true}) { desiredState } }`,
		map[string]any{"id": ops.row.ID.String()})
	if out["errors"] != nil || len(ops.stopped) != 1 || !ops.stopped[0].Force {
		t.Fatalf("terminate: %v %+v", out["errors"], ops.stopped)
	}
}

func TestPurgeDeploymentMutation(t *testing.T) {
	ops := newDeploymentFake()
	h := deploymentHandler(t, ops)
	out := postDeployment(t, h, `mutation($id: UUID!) { purgeDeployment(id: $id) { entityId } }`, map[string]any{"id": ops.row.ID.UUID()})
	if out["errors"] != nil || len(ops.purged) != 1 || ops.purged[0] != ops.row.ID {
		t.Fatalf("purge: %v %v", out["errors"], ops.purged)
	}
}

func TestUpdateDeploymentOutOfRangeCountIsInvalid(t *testing.T) {
	ops := newDeploymentFake()
	h := deploymentHandler(t, ops)
	out := postDeployment(t, h, `mutation($id: UUID!) { updateDeployment(id: $id, input: {replicaCount: 4294967296}) { name } }`,
		map[string]any{"id": ops.row.ID.String()})
	if out["errors"] == nil || len(ops.updated) != 0 {
		t.Fatalf("out of range: %v", out)
	}
}

func TestDeploymentManagedByIsReadOnly(t *testing.T) {
	ops := newDeploymentFake()
	h := deploymentHandler(t, ops)
	out := postDeployment(t, h, `query($id: UUID!) { deployment(id: $id) { managedBy } }`, map[string]any{"id": ops.row.ID.String()})
	if out["errors"] != nil {
		t.Fatalf("errors: %v", out["errors"])
	}
	if v, ok := out["data"].(map[string]any)["deployment"].(map[string]any)["managedBy"]; !ok || v != nil {
		t.Fatalf("managedBy = %v, %v, want null", v, ok)
	}
	out = postDeployment(t, h, `mutation($input: CreateDeploymentInput!) { createDeployment(input: $input) { name } }`,
		map[string]any{"input": map[string]any{"name": "web", "managedBy": "MODEL_DEPLOYMENT"}})
	if out["errors"] == nil {
		t.Fatal("managedBy is not an input")
	}
}

func (f *fakeDeployments) Create(_ context.Context, in deployment.CreateInput) (deployment.Deployment, error) {
	f.created = append(f.created, in.Revision)
	return f.row, nil
}

func (f *fakeDeployments) AddRevision(_ context.Context, in deployment.AddRevisionInput) (deployment.Revision, error) {
	f.created = append(f.created, in.Revision)
	return servedRevision(in.Revision), nil
}

func (f *fakeDeployments) GetRevision(context.Context, deployment.RevisionID) (deployment.Revision, error) {
	return servedRevision(f.created[len(f.created)-1]), nil
}

// servedRevision is the revision the store would answer for a request.
func servedRevision(in deployment.RevisionInput) deployment.Revision {
	out := deployment.Revision{Ports: in.Ports, MetricsEndpoint: in.MetricsEndpoint, CudaDevices: 1}
	if in.HealthCheck != nil {
		h := in.HealthCheck.Resolve()
		out.HealthCheck = &h
	}
	return out
}

// The inputs of the deployment API take no model: a request with one is refused by the schema.
func TestDeploymentInputsTakeNoModel(t *testing.T) {
	ops := newDeploymentFake()
	h := deploymentHandler(t, ops)
	for field, value := range map[string]any{
		"revisionPresetId": uuid.Must(uuid.NewV7()).String(), "runtimeVariantId": uuid.Must(uuid.NewV7()).String(),
		"presetValues": []any{}, "modelMountConfig": map[string]any{"vfolderId": uuid.Must(uuid.NewV7()).String()},
		"modelDefinition": map[string]any{},
	} {
		revision := map[string]any{"imageId": uuid.Must(uuid.NewV7()).String(), field: value}
		for name, out := range map[string]map[string]any{
			"createDeployment": postDeployment(t, h, `mutation($input: CreateDeploymentInput!) { createDeployment(input: $input) { name } }`,
				map[string]any{"input": map[string]any{
					"projectId": uuid.Must(uuid.NewV7()).String(), "resourceGroupId": uuid.Must(uuid.NewV7()).String(), "name": "web",
					"initialRevision": revision,
				}}),
			"addDeploymentRevision": postDeployment(t, h, `mutation($id: UUID!, $input: AddDeploymentRevisionInput!) { addDeploymentRevision(deploymentId: $id, input: $input) { cudaDevices } }`,
				map[string]any{"id": ops.row.ID.String(), "input": revision}),
		} {
			if errs, ok := out["errors"].([]any); !ok || !strings.Contains(fmt.Sprint(errs), field) {
				t.Errorf("%s with %s: %v", name, field, out)
			}
		}
	}
	if len(ops.created) != 0 {
		t.Errorf("revisions written = %+v", ops.created)
	}
}

const servingSelection = `{ cudaDevices ports { port protocol }
	healthCheck { port path interval maxRetries initialDelay maxWaitTime expectedStatusCode } metricsEndpoint { port path } }`

func TestDeploymentRevisionServingFields(t *testing.T) {
	ops := newDeploymentFake()
	h := deploymentHandler(t, ops)
	revision := map[string]any{
		"imageId":         uuid.Must(uuid.NewV7()).String(),
		"ports":           []any{map[string]any{"port": 8000, "protocol": "HTTP"}},
		"healthCheck":     map[string]any{"port": 8000},
		"metricsEndpoint": map[string]any{"port": 8000, "path": "/metrics"},
	}
	out := postDeployment(t, h, `mutation($input: CreateDeploymentInput!) { createDeployment(input: $input) { name } }`,
		map[string]any{"input": map[string]any{
			"projectId": uuid.Must(uuid.NewV7()).String(), "resourceGroupId": uuid.Must(uuid.NewV7()).String(), "name": "web",
			"initialRevision": revision,
		}})
	if out["errors"] != nil {
		t.Fatalf("createDeployment: %v", out["errors"])
	}
	out = postDeployment(t, h, `mutation($id: UUID!, $input: AddDeploymentRevisionInput!) { addDeploymentRevision(deploymentId: $id, input: $input) `+servingSelection+` }`,
		map[string]any{"id": ops.row.ID.String(), "input": revision})
	if out["errors"] != nil {
		t.Fatalf("addDeploymentRevision: %v", out["errors"])
	}
	added := out["data"].(map[string]any)["addDeploymentRevision"]
	out = postDeployment(t, h, `query($id: UUID!) { deploymentRevision(id: $id) `+servingSelection+` }`,
		map[string]any{"id": uuid.Must(uuid.NewV7()).String()})
	if out["errors"] != nil {
		t.Fatalf("deploymentRevision: %v", out["errors"])
	}
	if len(ops.created) != 2 {
		t.Fatalf("inputs = %d, want the create and the add", len(ops.created))
	}
	// gqlgen fills the defaults of the SDL, which must be those of the domain.
	want := deployment.HealthCheckInput{Port: 8000}.Resolve()
	for _, in := range ops.created {
		c := in.HealthCheck
		if in.NamesModel() || c == nil || c.Path == nil || c.Interval == nil || c.MaxRetries == nil || c.InitialDelay == nil ||
			c.MaxWaitTime == nil || c.ExpectedStatusCode == nil {
			t.Fatalf("input = %+v, want no model and every default filled by the SDL", in)
		}
		if got := c.Resolve(); got != want {
			t.Errorf("SDL defaults = %+v, domain defaults = %+v", got, want)
		}
		if len(in.Ports) != 1 || in.Ports[0] != (deployment.Port{Port: 8000, Protocol: deployment.PortHTTP}) {
			t.Errorf("ports = %v", in.Ports)
		}
	}
	const wantJSON = `{"cudaDevices":1,"healthCheck":{"expectedStatusCode":200,"initialDelay":60,"interval":10,"maxRetries":10,"maxWaitTime":15,"path":"/health","port":8000},` +
		`"metricsEndpoint":{"path":"/metrics","port":8000},"ports":[{"port":8000,"protocol":"HTTP"}]}`
	for name, got := range map[string]any{"addDeploymentRevision": added, "deploymentRevision": out["data"].(map[string]any)["deploymentRevision"]} {
		b, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != wantJSON {
			t.Errorf("%s = %s, want %s", name, b, wantJSON)
		}
	}
}

func TestDeploymentRoutePort(t *testing.T) {
	ops := newDeploymentFake()
	h := deploymentHandler(t, ops)
	chosen := int32(8001)
	ops.row.RoutePort = &chosen
	query := `query($id: UUID!) { deployment(id: $id) { routePort } }`
	out := postDeployment(t, h, query, map[string]any{"id": ops.row.ID.String()})
	if out["errors"] != nil || out["data"].(map[string]any)["deployment"].(map[string]any)["routePort"] != float64(8001) {
		t.Fatalf("get = %v", out)
	}
}

// The updates take neither the public setting nor the port of the route, and the other fields.
func TestUpdateDeploymentRefusesTheRemovedInputs(t *testing.T) {
	ops := newDeploymentFake()
	h := deploymentHandler(t, ops)
	id := ops.row.ID.String()
	for _, input := range []string{
		"openToPublic: true", "openToPublic: false", "openToPublic: null", "routePort: 8001", "routePort: null",
	} {
		for _, mutation := range []string{
			`mutation($id: UUID!) { updateDeployment(id: $id, input: {name: "x", ` + input + `}) { name } }`,
			`mutation($id: UUID!) { partialBulkUpdateDeployment(input: {items: [{id: $id, input: {name: "x", ` + input + `}}]}) { successes { name } } }`,
		} {
			out := postDeployment(t, h, mutation, map[string]any{"id": id})
			if out["errors"] == nil || len(ops.updated) != 0 {
				t.Errorf("%s: %v, updated %d", input, out, len(ops.updated))
			}
		}
	}
	out := postDeployment(t, h, `mutation($id: UUID!) { updateDeployment(id: $id, input: {name: "x"}) { name } }`,
		map[string]any{"id": id})
	if out["errors"] != nil || len(ops.updated) != 1 {
		t.Fatalf("name: %v", out["errors"])
	}
	if v, _ := ops.updated[0].Input.Name.Get(); v != "x" {
		t.Errorf("name = %q", v)
	}
}
