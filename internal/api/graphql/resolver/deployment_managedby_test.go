package resolver_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func (f *fakeDeployments) ScopedSearch(_ context.Context, _ deployment.Scope, in deployment.SearchInput) (query.Result[deployment.Deployment], error) {
	f.search = append(f.search, in)
	return query.Result[deployment.Deployment]{}, nil
}

func TestScopedDeploymentsConvertsManagedBy(t *testing.T) {
	ops := newDeploymentFake()
	r := postDeployment(t, deploymentHandler(t, ops), `{ scopedDeployments(scope: {projectIds: ["`+uuid.Must(uuid.NewV7()).String()+`"]}, filter: {managedBy: {equals: MODEL_DEPLOYMENT}}) { totalCount } }`, nil)
	if r["errors"] != nil || len(ops.search) != 1 {
		t.Fatalf("response = %v, searches = %d", r, len(ops.search))
	}
	got := ops.search[0].Filter.ManagedBy
	if got == nil || got.Equals == nil || *got.Equals != deployment.ManagerModelDeployment {
		t.Fatalf("managed by = %+v", got)
	}
}
