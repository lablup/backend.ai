package resourcegroupsrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/resourcegroupapi/resourcegroupapitest"
	resourcegroupsrest "github.com/lablup/backend.ai/internal/api/rest/resourcegroups"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

func newAPI(t *testing.T) (*http.ServeMux, *resourcegroupapitest.Fake) {
	t.Helper()
	f := resourcegroupapitest.New()
	mux := http.NewServeMux()
	resourcegroupsrest.Mount(mux, "/api", f.Stores(), validate.New())
	return mux, f
}

func do(mux *http.ServeMux, method, path, body string) (int, map[string]any) {
	req := httptest.NewRequestWithContext(context.Background(), method, "/api/v2/resource-groups"+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestCreateAnswersTheResourcesOfTheGroup(t *testing.T) {
	mux, f := newAPI(t)
	status, body := do(mux, http.MethodPost, "", `{"name":"gpu","allowed_session_types":["batch"],"is_default":true}`)
	if status != http.StatusCreated {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	if f.Created.Name != "gpu" || f.Created.IsDefault == nil || !*f.Created.IsDefault || len(f.Created.AllowedSessionTypes) != 1 {
		t.Errorf("input = %+v", f.Created)
	}
	info, _ := body["resource_info"].(map[string]any)
	if capacity, _ := info["capacity"].([]any); len(capacity) != 1 {
		t.Errorf("resource_info = %v", body["resource_info"])
	}
}

func TestUpdateTellsOmittedSetAndNullNetworkDriverApart(t *testing.T) {
	mux, f := newAPI(t)
	id := "/" + uuid.Must(uuid.NewV7()).String()
	for _, c := range []struct {
		body               string
		omitted, set, null bool
	}{
		{`{"is_active":true}`, true, false, false},
		{`{"network_driver":"kubernetes"}`, false, true, false},
		{`{"network_driver":null}`, false, false, true},
	} {
		if status, body := do(mux, http.MethodPatch, id, c.body); status != http.StatusOK {
			t.Fatalf("body %s: status = %d, %v", c.body, status, body)
		}
		d := f.Updated.NetworkDriver
		if d.IsOmitted() != c.omitted || d.IsSet() != c.set || d.IsNull() != c.null {
			t.Errorf("body %s: omitted %v, set %v, null %v", c.body, d.IsOmitted(), d.IsSet(), d.IsNull())
		}
	}
	for _, b := range []string{`{"network_driver":""}`, `{"network_driver":"Bad Name"}`} {
		if status, _ := do(mux, http.MethodPatch, id, b); status != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", b, status)
		}
	}
}

func TestTheClusterAndTheNodeLabelValuesAreTaken(t *testing.T) {
	mux, f := newAPI(t)
	cluster := uuid.Must(uuid.NewV7())
	status, body := do(mux, http.MethodPost, "", `{"name":"gpu","execution_environment_id":"`+cluster.String()+`","node_label_values":["b","a"]}`)
	if status != http.StatusCreated {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	if in := f.Created; in.ExecutionEnvironmentID == nil || in.ExecutionEnvironmentID.UUID() != cluster || !slices.Equal(in.NodeLabelValues, []string{"b", "a"}) {
		t.Errorf("create input = %+v", in)
	}
	id := "/" + uuid.Must(uuid.NewV7()).String()
	if status, body := do(mux, http.MethodPatch, id, `{"execution_environment_id":null}`); status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	if in := f.Updated; !in.ExecutionEnvironmentID.IsNull() || in.NodeLabelValues != nil {
		t.Errorf("update input = %+v, want the cluster cleared and the values kept", in)
	}
	if status, body := do(mux, http.MethodPatch, id, `{"execution_environment_id":"`+cluster.String()+`","node_label_values":["a"]}`); status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	if v, ok := f.Updated.ExecutionEnvironmentID.Get(); !ok || v.UUID() != cluster || !slices.Equal(f.Updated.NodeLabelValues, []string{"a"}) {
		t.Errorf("update input = %+v", f.Updated)
	}
	for _, b := range []string{`{"execution_environment_id":"x"}`, `{"node_label_values":["` + strings.Repeat(`a","`, 100) + `a"]}`} {
		if status, _ := do(mux, http.MethodPatch, id, b); status != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", b, status)
		}
	}
}

func TestCreateRejectsAnInvalidBody(t *testing.T) {
	mux, _ := newAPI(t)
	for _, b := range []string{`{}`, `{"name":""}`, `{"name":"a","allowed_session_types":["system"]}`} {
		if status, _ := do(mux, http.MethodPost, "", b); status != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", b, status)
		}
	}
}

func TestSearchConvertsTheFilter(t *testing.T) {
	mux, f := newAPI(t)
	status, body := do(mux, http.MethodPost, "/search", `{"filter":{"name":{"starts_with":"g"},"is_active":true},"limit":5,"order_by":[{"name":"asc"}]}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	in := f.Searched
	if in.Filter.Name == nil || *in.Filter.Name.StartsWith != "g" || in.Filter.IsActive == nil || !*in.Filter.IsActive ||
		*in.Page.Limit != 5 || len(in.Order) != 1 || in.Order[0].Field != resourcegroup.OrderName {
		t.Errorf("input = %+v", in)
	}
}

func TestSearchConvertsTheListOperators(t *testing.T) {
	mux, f := newAPI(t)
	status, body := do(mux, http.MethodPost, "/search", `{"filter":{"name":{"in":["a","b"]},"description":{"not_in":["c"]}},"limit":5}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	in := f.Searched.Filter
	if in.Name == nil || len(in.Name.In) != 2 || in.Description == nil || len(in.Description.NotIn) != 1 {
		t.Errorf("filter = %+v", in)
	}
}

func TestAggregateGroupsByABoolean(t *testing.T) {
	mux, f := newAPI(t)
	yes := true
	f.AggregateRes = query.AggregateResult{Groups: []query.AggregateGroup{{Keys: []query.GroupKey{{Bool: &yes}}, Values: query.AggregateValues{Count: 3}}}}
	status, body := do(mux, http.MethodPost, "/aggregate", `{"group_by":{"is_active":{}},"order_by":[{"is_active":"desc"}]}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	in := f.Aggregated
	if len(in.GroupBy) != 1 || in.GroupBy[0].Field != resourcegroup.GroupIsActive ||
		len(in.Order) != 1 || in.Order[0].Field != resourcegroup.PartIsActive || in.Order[0].Direction != query.Desc {
		t.Errorf("input = %+v", in)
	}
	groups, _ := body["groups"].([]any)
	if len(groups) != 1 {
		t.Fatalf("body = %v", body)
	}
	key, _ := groups[0].(map[string]any)["key"].(map[string]any)
	if key["is_active"] != true {
		t.Errorf("key = %v", key)
	}
	if status, _ := do(mux, http.MethodPost, "/aggregate", `{"group_by":{"is_public":{}}}`); status != http.StatusOK {
		t.Errorf("a group by is_public: status = %d", status)
	}
}

func TestPurgeAnswersAConflict(t *testing.T) {
	mux, f := newAPI(t)
	f.PurgeErr = resourcegroup.PurgeBlocked()
	if status, _ := do(mux, http.MethodPost, "/"+f.RG.ID.String()+"/purge", ""); status != http.StatusConflict {
		t.Errorf("status = %d, want 409", status)
	}
	f.PurgeErr = nil
	if status, _ := do(mux, http.MethodPost, "/"+f.RG.ID.String()+"/purge", ""); status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
}

func TestPurgeAnswersWithoutReadingTheResources(t *testing.T) {
	mux, f := newAPI(t)
	status, body := do(mux, http.MethodPost, "/"+f.RG.ID.String()+"/purge", "")
	if status != http.StatusOK || body["name"] != "gpu" {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	status, body = do(mux, http.MethodPost, "/partial-bulk-purge", `{"ids":["`+f.RG.ID.String()+`"]}`)
	if status != http.StatusOK {
		t.Fatalf("bulk status = %d, body = %v", status, body)
	}
	if f.InfoCalls != 0 {
		t.Errorf("Info was called %d times by a purge, want 0", f.InfoCalls)
	}
}

func TestRelationFiltersAreConverted(t *testing.T) {
	mux, f := newAPI(t)
	for _, rel := range []string{"domains", "projects", "users", "sessions", "deployments"} {
		filter := `{"` + rel + `":{"exists":true}}`
		for path, body := range map[string]string{
			"/search":    `{"filter":` + filter + `}`,
			"/aggregate": `{"filter":` + filter + `}`,
			"/search#or": `{"filter":{"OR":[` + filter + `]}}`,
		} {
			if status, _ := do(mux, http.MethodPost, strings.TrimSuffix(path, "#or"), body); status != http.StatusOK {
				t.Errorf("%s on %s: status = %d, want 200", rel, path, status)
			}
		}
	}
	if status, _ := do(mux, http.MethodPost, "/search", `{"filter":{"OR":[{"deployments":{"exists":true}}]}}`); status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if len(f.Searched.Filter.Or) != 1 || f.Searched.Filter.Or[0].Deployments == nil || f.Searched.Filter.Or[0].Deployments.Exists == nil {
		t.Errorf("the nested filter lost its relation: %+v", f.Searched.Filter)
	}
}

func capacityOf(t *testing.T, item map[string]any) int {
	t.Helper()
	info, _ := item["resource_info"].(map[string]any)
	capacity, _ := info["capacity"].([]any)
	return len(capacity)
}

func forbidden() error {
	return errcode.NewEntity(resourcegroup.Type(), errcode.Read, errcode.Forbidden)
}

func TestWriteAnswersWithEmptyResourcesWhenTheReadIsDenied(t *testing.T) {
	mux, f := newAPI(t)
	f.InfoFailed = map[entity.ResourceGroupID]error{f.RG.ID: forbidden()}
	status, body := do(mux, http.MethodPost, "", `{"name":"gpu"}`)
	if status != http.StatusCreated || capacityOf(t, body) != 0 {
		t.Fatalf("create: status = %d, body = %v", status, body)
	}
	if status, _ := do(mux, http.MethodGet, "/"+f.RG.ID.String(), ""); status != http.StatusForbidden {
		t.Errorf("a read that is denied: status = %d, want 403", status)
	}
}

func TestWriteAnswersAnErrorOtherThanADeniedRead(t *testing.T) {
	mux, f := newAPI(t)
	f.InfoFailed = map[entity.ResourceGroupID]error{f.RG.ID: errcode.NewEntity(resourcegroup.Type(), errcode.Read, errcode.Internal)}
	if status, _ := do(mux, http.MethodPost, "", `{"name":"gpu"}`); status != http.StatusInternalServerError {
		t.Errorf("a failed item that is not denied: status = %d, want 500", status)
	}
	f.InfoFailed = nil
	f.InfoErr = errcode.NewEntity(resourcegroup.Type(), errcode.Read, errcode.Forbidden)
	if status, _ := do(mux, http.MethodPost, "", `{"name":"gpu"}`); status != http.StatusForbidden {
		t.Errorf("a failed read of the whole call: status = %d, want 403", status)
	}
}

func TestBulkUpdateKeepsTheResourcesOfTheGroupsThatCanBeRead(t *testing.T) {
	mux, f := newAPI(t)
	readable, denied := resourcegroupapitest.Group("a"), resourcegroupapitest.Group("b")
	f.Groups = []resourcegroup.ResourceGroup{readable, denied}
	f.InfoFailed = map[entity.ResourceGroupID]error{denied.ID: forbidden()}
	body := `{"items":[{"id":"` + readable.ID.String() + `","input":{"is_active":false}},{"id":"` + denied.ID.String() + `","input":{"is_active":false}}]}`
	status, out := do(mux, http.MethodPost, "/partial-bulk-update", body)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, out)
	}
	items, _ := out["successes"].([]any)
	if len(items) != 2 {
		t.Fatalf("successes = %v", out["successes"])
	}
	for _, it := range items {
		m, _ := it.(map[string]any)
		want := 1
		if m["name"] == "b" {
			want = 0
		}
		if got := capacityOf(t, m); got != want {
			t.Errorf("%v: capacity slots = %d, want %d", m["name"], got, want)
		}
	}
}

func TestTheClusterAndTheNodeLabelValuesAreAnswered(t *testing.T) {
	mux, f := newAPI(t)
	cluster := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	for _, c := range []struct {
		cluster *entity.ExecutionEnvironmentID
		values  []string
		want    string
	}{
		{&cluster, []string{"b", "a"}, `["` + cluster.String() + `",["b","a"]]`},
		{nil, nil, `[null,[]]`},
	} {
		f.RG.ExecutionEnvironmentID, f.RG.NodeLabelValues = c.cluster, c.values
		status, body := do(mux, http.MethodGet, "/"+f.RG.ID.String(), "")
		got, err := json.Marshal([]any{body["execution_environment_id"], body["node_label_values"]})
		if status != http.StatusOK || err != nil || string(got) != c.want {
			t.Errorf("status = %d, %v, cluster and values = %s, want %s", status, err, got, c.want)
		}
	}
}

func TestResourceInfoAnswersTheDevicesPerModel(t *testing.T) {
	mux, f := newAPI(t)
	model := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	f.InfoDevices = []resourcegroup.DeviceCount{{Memory: "40", Total: 1, Free: 1}, {DeviceModelID: &model, Memory: "80", Total: 6, Free: 2}}
	status, body := do(mux, http.MethodGet, "/"+f.RG.ID.String(), "")
	info, _ := body["resource_info"].(map[string]any)
	got, err := json.Marshal(info["devices"])
	want := `[{"device_model_id":null,"free":1,"memory":"40","total":1},{"device_model_id":"` + model.UUID().String() + `","free":2,"memory":"80","total":6}]`
	if status != http.StatusOK || err != nil || string(got) != want {
		t.Errorf("status = %d, %v, devices = %s, want %s", status, err, got, want)
	}
}
