package resolver_test

import (
	"context"
	"testing"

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

type searchedModels struct {
	*fakeModels
	searches []deployment.ModelSearchInput
	scopes   []deployment.Scope
}

func (f *searchedModels) ScopedSearchModels(_ context.Context, scope deployment.Scope, in deployment.ModelSearchInput) (query.Result[deployment.ModelDeployment], error) {
	f.searches, f.scopes = append(f.searches, in), append(f.scopes, scope)
	return query.Result[deployment.ModelDeployment]{Items: []deployment.ModelDeployment{f.model}, Total: 1}, nil
}

func (f *searchedModels) ScopedAggregateModels(_ context.Context, scopes []deployment.Scope, _ deployment.ModelAggregateInput) ([]deployment.ScopedAggregate, error) {
	return []deployment.ScopedAggregate{{Scope: scopes[0], Result: query.AggregateResult{Total: query.AggregateValues{Count: 1}}}}, nil
}

func TestSearchModelDeployments(t *testing.T) {
	ops := &searchedModels{fakeModels: &fakeModels{fakeDeployments: newDeploymentFake()}}
	ops.model = deployment.ModelDeployment{ID: entity.NewID[modeldeployment.Kind](ops.row.ID.UUID())}
	res, err := resolver.New(domainapi.Stores{Domains: nilDomains{}, Registries: nilRegistries{}}, &historyapitest.Fake{})
	if err != nil {
		t.Fatal(err)
	}
	res.UseDeployments(ops)
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)

	project, folder := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	got := postDeployment(t, h, `query($s: ModelDeploymentScope!, $f: ScopedModelDeploymentFilter) {
		scopedModelDeployments(scope: $s, filter: $f, orderBy: [{name: ASC}], limit: 1) { items { entityId deployment { name } } } }`, map[string]any{
		"s": map[string]any{"projectIds": []any{project}},
		"f": map[string]any{"name": map[string]any{"equals": "web"}, "currentRevision": map[string]any{"some": map[string]any{"modelVfolderId": map[string]any{"equals": folder}}}},
	})
	if got["errors"] != nil || len(ops.searches) != 1 {
		t.Fatalf("search = %v", got)
	}
	in := ops.searches[0]
	if in.Filter.Deployment.Name == nil || *in.Filter.Deployment.Name.Equals != "web" || in.Filter.CurrentRevision == nil ||
		*in.Filter.CurrentRevision.Some.ModelVFolderID.Equals != folder || len(in.Order) != 1 || in.Order[0].Field != deployment.OrderName || !in.Skip.Total {
		t.Fatalf("input = %+v", in)
	}
	if p := ops.scopes[0].Projects; len(p) != 1 || p[0].UUID() != project {
		t.Fatalf("scope = %+v", ops.scopes[0])
	}

	got = postDeployment(t, h, `query($s: [ModelDeploymentAggregateScopeInput!]!) {
		scopedModelDeploymentAggregates(scope: $s) { scope { projectId } total { count } error } }`, map[string]any{"s": []any{map[string]any{"projectId": project}}})
	if got["errors"] != nil {
		t.Fatalf("aggregate = %v", got)
	}
	agg := got["data"].(map[string]any)["scopedModelDeploymentAggregates"].([]any)[0].(map[string]any)
	if agg["total"].(map[string]any)["count"] != float64(1) || agg["error"] != nil || agg["scope"].(map[string]any)["projectId"] != project.String() {
		t.Fatalf("aggregate = %v", agg)
	}
}
