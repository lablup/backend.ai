package deploymentsrest_test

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
	deploymentsrest "github.com/lablup/backend.ai/internal/api/rest/deployments"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

type fakeOps struct {
	deploymentapi.Ops
	row     deployment.Deployment
	updated []deployment.UpdateItem
	search  []deployment.SearchInput
	stopped []deployment.BulkTerminateInput
	purged  []entity.DeploymentID

	revisionScopes []entity.DeploymentID
	created        []deployment.CreateInput
	added          []deployment.AddRevisionInput
}

func (f *fakeOps) Get(context.Context, entity.DeploymentID) (deployment.Deployment, error) {
	return f.row, nil
}

func (f *fakeOps) Update(_ context.Context, id entity.DeploymentID, in deployment.UpdateInput) (deployment.Deployment, error) {
	f.updated = append(f.updated, deployment.UpdateItem{ID: id, Input: in})
	return f.row, nil
}

func (f *fakeOps) PartialBulkUpdate(_ context.Context, items []deployment.UpdateItem) (query.Partial[entity.DeploymentID, deployment.Deployment], error) {
	f.updated = append(f.updated, items...)
	return query.Partial[entity.DeploymentID, deployment.Deployment]{Successes: []deployment.Deployment{f.row}}, nil
}

func (f *fakeOps) GlobalSearch(_ context.Context, in deployment.SearchInput) (query.Result[deployment.Deployment], error) {
	f.search = append(f.search, in)
	return query.Result[deployment.Deployment]{Items: []deployment.Deployment{f.row}, Total: 1}, nil
}

func (f *fakeOps) Purge(_ context.Context, id entity.DeploymentID) (deployment.Deployment, error) {
	f.purged = append(f.purged, id)
	return f.row, nil
}

func (f *fakeOps) Terminate(_ context.Context, id entity.DeploymentID, in deployment.TerminateInput) (deployment.Deployment, error) {
	f.stopped = append(f.stopped, deployment.BulkTerminateInput{IDs: []entity.DeploymentID{id}, Force: in.Force})
	d := f.row
	d.DesiredState = deployment.DesiredTerminated
	return d, nil
}

func (f *fakeOps) PartialBulkTerminate(_ context.Context, in deployment.BulkTerminateInput) (query.Partial[entity.DeploymentID, deployment.Deployment], error) {
	f.stopped = append(f.stopped, in)
	return query.Partial[entity.DeploymentID, deployment.Deployment]{Successes: []deployment.Deployment{f.row}}, nil
}

func newServer(t *testing.T) (*httptest.Server, *fakeOps) {
	t.Helper()
	ops := &fakeOps{row: deployment.Deployment{
		ID:                   entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7())),
		Name:                 "web",
		Tags:                 []string{},
		DesiredState:         deployment.DesiredReady,
		State:                deployment.StatePending,
		Strategy:             "rolling",
		StrategySettings:     []byte(`{}`),
		AgentSelectionPolicy: deployment.AgentSelectionPreferred,
		CreatedAt:            time.Unix(1, 0).UTC(),
		UpdatedAt:            time.Unix(2, 0).UTC(),
	}}
	return serve(t, ops), ops
}

func serve(t *testing.T, ops deploymentapi.Ops) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	deploymentsrest.Mount(mux, "/api", deploymentsrest.Stores{Deployments: ops}, validate.New())
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func do(t *testing.T, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var r *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	} else {
		r = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, url, r)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestGetUpdateAndSearch(t *testing.T) {
	srv, ops := newServer(t)
	base := srv.URL + "/api/v2/deployments"
	status, got := do(t, http.MethodGet, base+"/"+ops.row.ID.String(), nil)
	if status != http.StatusOK || got["name"] != "web" || got["state"] != "pending" {
		t.Fatalf("get = %d %v", status, got)
	}
	status, _ = do(t, http.MethodPatch, base+"/"+ops.row.ID.String(), map[string]any{"replica_count": 4, "name": "api"})
	if status != http.StatusOK {
		t.Fatalf("patch status = %d", status)
	}
	if n, _ := ops.updated[0].Input.ReplicaCount.Get(); n != 4 {
		t.Fatalf("replica count = %d", n)
	}
	status, got = do(t, http.MethodPatch, base+"/"+ops.row.ID.String(), map[string]any{"replica_count": -1})
	if status != http.StatusBadRequest {
		t.Fatalf("a negative replica count is 400, got %d %v", status, got)
	}
	status, got = do(t, http.MethodPost, base+"/search", map[string]any{"filter": map[string]any{"name": map[string]any{"equals": "web"}}, "limit": 3})
	if status != http.StatusOK || got["total_count"] != float64(1) {
		t.Fatalf("search = %d %v", status, got)
	}
	if *ops.search[0].Filter.Name.Equals != "web" || *ops.search[0].Page.Limit != 3 {
		t.Fatalf("search input = %+v", ops.search[0])
	}
	status, _ = do(t, http.MethodPost, base+"/search", map[string]any{"filter": map[string]any{"replica_count": map[string]any{"equals": 1}}})
	if status != http.StatusOK || ops.search[len(ops.search)-1].Filter.ReplicaCount == nil {
		t.Fatalf("a replica count filter is applied, got %d %+v", status, ops.search[len(ops.search)-1].Filter)
	}
}

func TestPurge(t *testing.T) {
	srv, ops := newServer(t)
	status, got := do(t, http.MethodPost, srv.URL+"/api/v2/deployments/"+ops.row.ID.String()+"/purge", nil)
	if status != http.StatusOK || got["id"] != ops.row.ID.String() || len(ops.purged) != 1 || ops.purged[0] != ops.row.ID {
		t.Fatalf("purge = %d %v %v", status, got, ops.purged)
	}
}

func TestTerminate(t *testing.T) {
	srv, ops := newServer(t)
	base := srv.URL + "/api/v2/deployments"
	status, got := do(t, http.MethodPost, base+"/"+ops.row.ID.String()+"/terminate", map[string]any{"force": true})
	if status != http.StatusAccepted || got["desired_state"] != "terminated" || !ops.stopped[0].Force {
		t.Fatalf("terminate = %d %v %+v", status, got, ops.stopped)
	}
	status, _ = do(t, http.MethodPost, base+"/partial-bulk-terminate", map[string]any{"ids": []string{ops.row.ID.String()}})
	if status != http.StatusAccepted || ops.stopped[1].Force || len(ops.stopped[1].IDs) != 1 {
		t.Fatalf("bulk terminate = %d %+v", status, ops.stopped)
	}
}

func TestUpdateOutOfRangeCountIsInvalid(t *testing.T) {
	srv, ops := newServer(t)
	status, got := do(t, http.MethodPatch, srv.URL+"/api/v2/deployments/"+ops.row.ID.String(), map[string]any{"replica_count": 4294967296})
	if status != http.StatusBadRequest || len(ops.updated) != 0 {
		t.Fatalf("out of range = %d %v", status, got)
	}
}

func (f *fakeOps) SearchRevisions(_ context.Context, id entity.DeploymentID, in deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]) (query.Result[deployment.Revision], error) {
	f.revisionScopes = append(f.revisionScopes, id)
	return query.Result[deployment.Revision]{Total: 0}, nil
}

func TestRevisionSearchKeepsTheDeployment(t *testing.T) {
	srv, ops := newServer(t)
	id := uuid.Must(uuid.NewV7())
	status, got := do(t, http.MethodPost, srv.URL+"/api/v2/deployments/"+id.String()+"/revisions/search", map[string]any{})
	if status != http.StatusOK || len(ops.revisionScopes) != 1 || ops.revisionScopes[0].UUID() != id {
		t.Fatalf("revisions = %d %v %v", status, got, ops.revisionScopes)
	}
}

func (f *fakeOps) Create(_ context.Context, in deployment.CreateInput) (deployment.Deployment, error) {
	f.created = append(f.created, in)
	return f.row, nil
}

func (f *fakeOps) GetRevision(context.Context, deployment.RevisionID) (deployment.Revision, error) {
	in := f.created[len(f.created)-1].Revision
	check := in.HealthCheck.Resolve()
	return deployment.Revision{Ports: in.Ports, HealthCheck: &check, MetricsEndpoint: in.MetricsEndpoint, CudaDevices: 1}, nil
}

func TestCreateOfAGeneralDeploymentTakesAndAnswersThePorts(t *testing.T) {
	srv, ops := newServer(t)
	status, got := do(t, http.MethodPost, srv.URL+"/api/v2/deployments", map[string]any{
		"project_id": uuid.Must(uuid.NewV7()), "resource_group_id": uuid.Must(uuid.NewV7()), "name": "web", "managed_by": "model_deployment",
		"initial_revision": map[string]any{
			"image_id":         uuid.Must(uuid.NewV7()),
			"ports":            []any{map[string]any{"port": 8000, "protocol": "http"}},
			"health_check":     map[string]any{"port": 8000, "path": "/ready"},
			"metrics_endpoint": map[string]any{"port": 8000, "path": "/metrics"},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create = %d %v", status, got)
	}
	if v, ok := got["managed_by"]; !ok || v != nil {
		t.Fatalf("managed_by = %v, %v, want null", v, ok)
	}
	if ops.created[0].Revision.ModelMount != nil || ops.created[0].Revision.NamesModel() {
		t.Fatalf("revision = %+v, want no model", ops.created[0].Revision)
	}
	status, got = do(t, http.MethodGet, srv.URL+"/api/v2/deployment-revisions/"+uuid.Must(uuid.NewV7()).String(), nil)
	if status != http.StatusOK {
		t.Fatalf("get = %d %v", status, got)
	}
	want := `{"cuda_devices":1,"health_check":{"expected_status_code":200,"initial_delay":60,"interval":10,"max_retries":10,"max_wait_time":15,"path":"/ready","port":8000},` +
		`"metrics_endpoint":{"path":"/metrics","port":8000},"ports":[{"port":8000,"protocol":"http"}]}`
	part := map[string]any{}
	for _, k := range []string{"cuda_devices", "health_check", "metrics_endpoint", "ports"} {
		part[k] = got[k]
	}
	b, err := json.Marshal(part)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != want {
		t.Fatalf("revision = %s, want %s", b, want)
	}
}

func (f *fakeOps) AddRevision(_ context.Context, in deployment.AddRevisionInput) (deployment.Revision, error) {
	f.added = append(f.added, in)
	check := in.Revision.HealthCheck.Resolve()
	return deployment.Revision{Ports: in.Revision.Ports, HealthCheck: &check, MetricsEndpoint: in.Revision.MetricsEndpoint}, nil
}

func TestAddRevisionTakesAndAnswersThePorts(t *testing.T) {
	srv, ops := newServer(t)
	status, got := do(t, http.MethodPost, srv.URL+"/api/v2/deployments/"+ops.row.ID.String()+"/revisions", map[string]any{
		"image_id":         uuid.Must(uuid.NewV7()),
		"ports":            []any{map[string]any{"port": 8000, "protocol": "http"}},
		"health_check":     map[string]any{"port": 8000},
		"metrics_endpoint": map[string]any{"port": 8000, "path": "/metrics"},
	})
	if status != http.StatusCreated {
		t.Fatalf("add = %d %v", status, got)
	}
	in := ops.added[0].Revision
	if in.NamesModel() || len(in.Ports) != 1 || in.HealthCheck == nil || in.HealthCheck.Port != 8000 || in.MetricsEndpoint == nil {
		t.Fatalf("input = %+v", in)
	}
	check, ok := got["health_check"].(map[string]any)
	if !ok || check["path"] != "/health" || got["metrics_endpoint"] == nil {
		t.Fatalf("revision = %v", got)
	}
}

// A field the body does not have is ignored, as in the other request bodies of v2: a request
// with the model fields writes a revision with no model.
func TestModelFieldsOfARequestBodyAreIgnored(t *testing.T) {
	srv, ops := newServer(t)
	revision := map[string]any{
		"image_id": uuid.Must(uuid.NewV7()), "revision_preset_id": uuid.Must(uuid.NewV7()), "runtime_variant_id": uuid.Must(uuid.NewV7()),
		"preset_values": []any{}, "model_mount_config": map[string]any{"vfolder_id": uuid.Must(uuid.NewV7())},
		"ports": []any{map[string]any{"port": 8000, "protocol": "http"}}, "health_check": map[string]any{"port": 8000},
		"model_definition": map[string]any{},
	}
	status, got := do(t, http.MethodPost, srv.URL+"/api/v2/deployments", map[string]any{
		"project_id": uuid.Must(uuid.NewV7()), "resource_group_id": uuid.Must(uuid.NewV7()), "name": "web", "initial_revision": revision,
	})
	if status != http.StatusCreated || ops.created[0].Revision.NamesModel() {
		t.Fatalf("create = %d %v", status, got)
	}
	status, got = do(t, http.MethodPost, srv.URL+"/api/v2/deployments/"+ops.row.ID.String()+"/revisions", revision)
	if status != http.StatusCreated || ops.added[0].Revision.NamesModel() {
		t.Fatalf("add = %d %v", status, got)
	}
}

func TestRoutePort(t *testing.T) {
	srv, ops := newServer(t)
	url := srv.URL + "/api/v2/deployments/" + ops.row.ID.String()
	chosen := int32(8001)
	ops.row.RoutePort = &chosen
	if status, got := do(t, http.MethodGet, url, nil); status != http.StatusOK || got["route_port"] != float64(8001) {
		t.Fatalf("get = %d %v", status, got)
	}
	ops.row.RoutePort = nil
	if status, got := do(t, http.MethodGet, url, nil); status != http.StatusOK || got["route_port"] != nil {
		t.Fatalf("get with none chosen = %d %v", status, got)
	}
	status, got := do(t, http.MethodPost, srv.URL+"/api/v2/deployments", map[string]any{
		"project_id": uuid.Must(uuid.NewV7()), "resource_group_id": uuid.Must(uuid.NewV7()), "name": "web",
		"ingress_frontends": []any{map[string]any{"target_port": 8000, "ingress_gateway_group_id": uuid.Must(uuid.NewV7())}},
		"initial_revision":  map[string]any{"image_id": uuid.Must(uuid.NewV7())},
	})
	if status != http.StatusCreated || len(ops.created[0].Frontends) != 1 || ops.created[0].Frontends[0].TargetPort != 8000 {
		t.Fatalf("create = %d %v", status, got)
	}
}

func (f *fakeOps) UpdateGroupWeight(_ context.Context, id deployment.ReplicaGroupID, _ int32) (deployment.Group, error) {
	return deployment.Group{ID: id}, nil
}

// The updates answer bad request to the public setting and the port of the route, which the
// decoder would drop, and take the other fields. Another resource of the tag is not judged.
func TestUpdateRefusesTheRemovedInputs(t *testing.T) {
	srv, ops := newServer(t)
	base := srv.URL + "/api/v2/deployments"
	for _, in := range []map[string]any{
		{"open_to_public": true}, {"open_to_public": false}, {"open_to_public": nil},
		{"route_port": 8001}, {"route_port": nil}, {"Open_To_Public": false},
	} {
		in["name"] = "x"
		status, got := do(t, http.MethodPatch, base+"/"+ops.row.ID.String(), in)
		if status != http.StatusBadRequest || !strings.Contains(fmt.Sprint(got), "moveIngressFrontend") {
			t.Errorf("update %v = %d %v", in, status, got)
		}
		bulk := map[string]any{"items": []any{map[string]any{"id": ops.row.ID.String(), "input": in}}}
		status, got = do(t, http.MethodPost, base+"/partial-bulk-update", bulk)
		if status != http.StatusBadRequest || !strings.Contains(fmt.Sprint(got), "items[0].input.") {
			t.Errorf("bulk update %v = %d %v", in, status, got)
		}
	}
	if len(ops.updated) != 0 {
		t.Fatalf("updated = %+v", ops.updated)
	}
	name := map[string]any{"name": "x"}
	if status, got := do(t, http.MethodPatch, base+"/"+ops.row.ID.String(), name); status != http.StatusOK {
		t.Fatalf("update = %d %v", status, got)
	}
	bulk := map[string]any{"items": []any{map[string]any{"id": ops.row.ID.String(), "input": name}}}
	if status, got := do(t, http.MethodPost, base+"/partial-bulk-update", bulk); status != http.StatusOK || len(ops.updated) != 2 {
		t.Fatalf("bulk update = %d %v", status, got)
	}
	group := srv.URL + "/api/v2/replica-groups/" + uuid.Must(uuid.NewV7()).String()
	body := map[string]any{"traffic_weight": 1, "route_port": 8001, "open_to_public": false}
	if status, got := do(t, http.MethodPatch, group, body); status != http.StatusAccepted {
		t.Errorf("replica group = %d %v", status, got)
	}
}
