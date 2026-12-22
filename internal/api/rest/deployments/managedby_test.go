package deploymentsrest_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func (f *fakeOps) ScopedSearch(_ context.Context, _ deployment.Scope, in deployment.SearchInput) (query.Result[deployment.Deployment], error) {
	f.search = append(f.search, in)
	return query.Result[deployment.Deployment]{}, nil
}

func TestScopedSearchConvertsManagedBy(t *testing.T) {
	srv, ops := newServer(t)
	status, got := do(t, http.MethodPost, srv.URL+"/api/v2/deployments/scoped/search", map[string]any{
		"scope":  map[string]any{"project_ids": []string{uuid.Must(uuid.NewV7()).String()}},
		"filter": map[string]any{"managed_by": map[string]any{"equals": "model_deployment"}},
	})
	if status != http.StatusOK || len(ops.search) != 1 {
		t.Fatalf("search = %d %v", status, got)
	}
	f := ops.search[0].Filter.ManagedBy
	if f == nil || f.Equals == nil || *f.Equals != deployment.ManagerModelDeployment {
		t.Fatalf("managed by = %+v", f)
	}
}
