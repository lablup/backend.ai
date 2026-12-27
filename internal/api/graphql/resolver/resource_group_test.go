package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/resourcegroupapi/resourcegroupapitest"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

const resourceGroupFields = `name resourceInfo { capacity { slotName } }`

func postResourceGroup(t *testing.T, f *resourcegroupapitest.Fake, query string) response {
	t.Helper()
	return postResourceGroupWithin(t, f, 0, query)
}

// postResourceGroupWithin is postResourceGroup with the wait of the batches of the loaders.
func postResourceGroupWithin(t *testing.T, f *resourcegroupapitest.Fake, wait time.Duration, query string) response {
	t.Helper()
	root := &resolver.Resolver{Options: resolver.Options{NodeWait: wait}}
	root.UseResourceGroups(f.Stores())
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), root)
	body, err := json.Marshal(map[string]any{"query": query})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out response
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	return out
}

func deniedRead() error {
	return errcode.NewEntity(resourcegroup.Type(), errcode.Read, errcode.Forbidden)
}

type groupNode struct {
	Name         string `json:"name"`
	ResourceInfo struct {
		Capacity []struct{} `json:"capacity"`
	} `json:"resourceInfo"`
}

func TestCreateAnswersEmptyResourcesAndTheDeniedErrorWhenTheReadIsDenied(t *testing.T) {
	f := resourcegroupapitest.New()
	f.InfoFailed = map[entity.ResourceGroupID]error{f.RG.ID: deniedRead()}
	r := postResourceGroup(t, f, `mutation { adminCreateResourceGroup(input: {name: "gpu"}) { `+resourceGroupFields+` } }`)
	var got groupNode
	if err := json.Unmarshal(r.Data["adminCreateResourceGroup"], &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "gpu" || len(got.ResourceInfo.Capacity) != 0 {
		t.Errorf("group = %+v", got)
	}
	if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "resource-group_read_forbidden" {
		t.Errorf("errors = %+v, want one forbidden error", r.Errors)
	}
}

func TestCreateAnswersAnErrorOtherThanADeniedRead(t *testing.T) {
	f := resourcegroupapitest.New()
	f.InfoFailed = map[entity.ResourceGroupID]error{f.RG.ID: errcode.NewEntity(resourcegroup.Type(), errcode.Read, errcode.Internal)}
	r := postResourceGroup(t, f, `mutation { adminCreateResourceGroup(input: {name: "gpu"}) { `+resourceGroupFields+` } }`)
	if len(r.Errors) != 1 || string(r.Data["adminCreateResourceGroup"]) != "" && string(r.Data["adminCreateResourceGroup"]) != "null" {
		t.Errorf("data = %s, errors = %+v, want an error and no data", r.Data["adminCreateResourceGroup"], r.Errors)
	}
	f.InfoFailed = nil
	f.InfoErr = deniedRead()
	r = postResourceGroup(t, f, `mutation { adminCreateResourceGroup(input: {name: "gpu"}) { `+resourceGroupFields+` } }`)
	if len(r.Errors) != 1 || (string(r.Data["adminCreateResourceGroup"]) != "" && string(r.Data["adminCreateResourceGroup"]) != "null") {
		t.Errorf("a failed read of the whole call: data = %s, errors = %+v", r.Data["adminCreateResourceGroup"], r.Errors)
	}
}

func TestBulkUpdateKeepsTheResourcesOfTheGroupsThatCanBeRead(t *testing.T) {
	f := resourcegroupapitest.New()
	readable, denied := resourcegroupapitest.Group("a"), resourcegroupapitest.Group("b")
	f.Groups = []resourcegroup.ResourceGroup{readable, denied}
	f.InfoFailed = map[entity.ResourceGroupID]error{denied.ID: deniedRead()}
	q := `mutation { partialBulkUpdateResourceGroup(input: {items: [
		{id: "` + readable.ID.String() + `", input: {isActive: false}},
		{id: "` + denied.ID.String() + `", input: {isActive: false}}]}) { successes { ` + resourceGroupFields + ` } } }`
	r := postResourceGroup(t, f, q)
	var payload struct {
		Successes []groupNode `json:"successes"`
	}
	if err := json.Unmarshal(r.Data["partialBulkUpdateResourceGroup"], &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Successes) != 2 {
		t.Fatalf("successes = %+v", payload.Successes)
	}
	for _, g := range payload.Successes {
		want := 1
		if g.Name == "b" {
			want = 0
		}
		if got := len(g.ResourceInfo.Capacity); got != want {
			t.Errorf("%s: capacity slots = %d, want %d", g.Name, got, want)
		}
	}
	if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "resource-group_read_forbidden" {
		t.Errorf("errors = %+v, want one forbidden error", r.Errors)
	}
}

func TestAggregateGroupsByABoolean(t *testing.T) {
	f := resourcegroupapitest.New()
	no := false
	f.AggregateRes = query.AggregateResult{Groups: []query.AggregateGroup{{Keys: []query.GroupKey{{Bool: &no}}, Values: query.AggregateValues{Count: 2}}}}
	r := postResourceGroup(t, f, `{ adminResourceGroupAggregate(groupBy: {isActive: {}}, orderBy: [{isActive: DESC}]) { groups { key { isActive isPublic } count } } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	var got struct {
		Groups []struct {
			Key struct {
				IsActive *bool `json:"isActive"`
				IsPublic *bool `json:"isPublic"`
			} `json:"key"`
			Count int `json:"count"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(r.Data["adminResourceGroupAggregate"], &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Groups) != 1 || got.Groups[0].Key.IsActive == nil || *got.Groups[0].Key.IsActive || got.Groups[0].Key.IsPublic != nil || got.Groups[0].Count != 2 {
		t.Errorf("groups = %+v", got.Groups)
	}
	in := f.Aggregated
	if len(in.GroupBy) != 1 || in.GroupBy[0].Field != resourcegroup.GroupIsActive ||
		len(in.Order) != 1 || in.Order[0].Field != resourcegroup.PartIsActive || in.Order[0].Direction != query.Desc {
		t.Errorf("input = %+v", in)
	}
}

func TestTheClusterAndTheNodeLabelValuesAreAnswered(t *testing.T) {
	f := resourcegroupapitest.New()
	cluster := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	for _, c := range []struct {
		cluster *entity.ExecutionEnvironmentID
		values  []string
		want    string
	}{
		{&cluster, []string{"b", "a"}, `{"executionEnvironmentId":"` + cluster.UUID().String() + `","nodeLabelValues":["b","a"]}`},
		{nil, nil, `{"executionEnvironmentId":null,"nodeLabelValues":[]}`},
	} {
		f.RG.ExecutionEnvironmentID, f.RG.NodeLabelValues = c.cluster, c.values
		r := postResourceGroup(t, f, `mutation { adminCreateResourceGroup(input: {name: "gpu"}) { executionEnvironmentId nodeLabelValues } }`)
		if got := string(r.Data["adminCreateResourceGroup"]); len(r.Errors) != 0 || got != c.want {
			t.Errorf("errors = %+v, data = %s, want %s", r.Errors, got, c.want)
		}
	}
}

func TestTheClusterAndTheNodeLabelValuesAreTaken(t *testing.T) {
	f := resourcegroupapitest.New()
	cluster := uuid.Must(uuid.NewV7())
	r := postResourceGroup(t, f, `mutation { adminCreateResourceGroup(input: {name: "gpu", executionEnvironmentId: "`+cluster.String()+`", nodeLabelValues: ["b", "a"]}) { name } }`)
	if in := f.Created; len(r.Errors) != 0 || in.ExecutionEnvironmentID == nil || in.ExecutionEnvironmentID.UUID() != cluster || !slices.Equal(in.NodeLabelValues, []string{"b", "a"}) {
		t.Errorf("errors = %+v, create input = %+v", r.Errors, in)
	}
	update := func(input string) {
		t.Helper()
		r := postResourceGroup(t, f, `mutation { updateResourceGroup(id: "`+f.RG.ID.String()+`", input: `+input+`) { name } }`)
		if len(r.Errors) != 0 {
			t.Fatalf("%s: errors = %+v", input, r.Errors)
		}
	}
	update(`{executionEnvironmentId: null}`)
	if in := f.Updated; !in.ExecutionEnvironmentID.IsNull() || in.NodeLabelValues != nil {
		t.Errorf("update input = %+v, want the cluster cleared and the values kept", in)
	}
	update(`{nodeLabelValues: ["a"]}`)
	if in := f.Updated; !in.ExecutionEnvironmentID.IsOmitted() || !slices.Equal(in.NodeLabelValues, []string{"a"}) {
		t.Errorf("update input = %+v, want the cluster omitted", in)
	}
}

func TestResourceInfoAnswersTheDevicesPerModel(t *testing.T) {
	f := resourcegroupapitest.New()
	model := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	f.InfoDevices = []resourcegroup.DeviceCount{{Memory: "40", Total: 1, Free: 1}, {DeviceModelID: &model, Memory: "80", Total: 6, Free: 2}}
	root := &resolver.Resolver{}
	root.UseResourceGroups(f.Stores())
	root.UseDeviceModels(&deviceModels{item: devicemodel.DeviceModel{ID: model, DisplayName: "H100", Memory: "80"}})
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), root)
	body, err := json.Marshal(map[string]any{"query": `mutation { adminCreateResourceGroup(input: {name: "gpu"}) { resourceInfo { devices { deviceModelId deviceModel { displayName } memory total free } } } }`})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	want := `{"resourceInfo":{"devices":[{"deviceModelId":null,"deviceModel":null,"memory":"40","total":1,"free":1},` +
		`{"deviceModelId":"` + model.UUID().String() + `","deviceModel":{"displayName":"H100"},"memory":"80","total":6,"free":2}]}}`
	var out response
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	if got := string(out.Data["adminCreateResourceGroup"]); len(out.Errors) != 0 || got != want {
		t.Errorf("errors = %+v, data = %s, want %s", out.Errors, got, want)
	}
}
