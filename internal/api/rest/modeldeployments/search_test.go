package modeldeploymentsrest_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	modeldeploymentsrest "github.com/lablup/backend.ai/internal/api/rest/modeldeployments"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/query"
)

type searchedModels struct {
	*fakeModels
	searches   []deployment.ModelSearchInput
	scopes     []deployment.Scope
	aggregates []deployment.ModelAggregateInput
}

func (f *searchedModels) ScopedSearchModels(_ context.Context, scope deployment.Scope, in deployment.ModelSearchInput) (query.Result[deployment.ModelDeployment], error) {
	f.searches, f.scopes = append(f.searches, in), append(f.scopes, scope)
	return query.Result[deployment.ModelDeployment]{Items: []deployment.ModelDeployment{f.model}, Total: 1}, nil
}

func (f *searchedModels) GlobalAggregateModels(_ context.Context, in deployment.ModelAggregateInput) (query.AggregateResult, error) {
	f.aggregates = append(f.aggregates, in)
	return query.AggregateResult{Total: query.AggregateValues{Count: 2}, Groups: []query.AggregateGroup{
		{Keys: []query.GroupKey{{Text: new("ready")}}, Values: query.AggregateValues{Count: 2}},
	}}, nil
}

func TestSearchAndAggregateModelDeployments(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	ops := &searchedModels{fakeModels: &fakeModels{model: deployment.ModelDeployment{ID: entity.NewID[modeldeployment.Kind](id)}}}
	mux := http.NewServeMux()
	modeldeploymentsrest.Mount(mux, "/api", modeldeploymentsrest.Stores{Deployments: ops}, validate.New())
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	base := srv.URL + "/api/v2/model-deployments"
	project, folder := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	status, got := do(t, http.MethodPost, base+"/scoped/search", `{"scope":{"project_ids":["`+project.String()+`"]},"limit":1,"order_by":[{"name":"asc"}],
		"filter":{"OR":[{"name":{"equals":"web"}}],"current_revision":{"some":{"model_vfolder_id":{"equals":"`+folder.String()+`"}}}}}`)
	if status != http.StatusOK || !strings.Contains(got, id.String()) || !strings.Contains(got, `"total_count":1`) || len(ops.searches) != 1 {
		t.Fatalf("search = %d %s", status, got)
	}
	in := ops.searches[0]
	if len(in.Filter.Or) != 1 || *in.Filter.Or[0].Deployment.Name.Equals != "web" || in.Filter.CurrentRevision == nil ||
		*in.Filter.CurrentRevision.Some.ModelVFolderID.Equals != folder || len(in.Order) != 1 || in.Order[0].Field != deployment.OrderName {
		t.Fatalf("input = %+v", in)
	}
	if p := ops.scopes[0].Projects; len(p) != 1 || p[0].UUID() != project {
		t.Fatalf("scope = %+v", ops.scopes[0])
	}

	status, got = do(t, http.MethodPost, base+"/aggregate", `{"group_by":{"state":{}}}`)
	if status != http.StatusOK || !strings.Contains(got, `"state":"ready"`) || !strings.Contains(got, `"count":2`) {
		t.Fatalf("aggregate = %d %s", status, got)
	}
}
