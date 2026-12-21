package artifactapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lablup/backend.ai/internal/api/artifactapi"
	artifactregistriesrest "github.com/lablup/backend.ai/internal/api/rest/artifactregistries"
	artifactrevisionsrest "github.com/lablup/backend.ai/internal/api/rest/artifactrevisions"
	artifactsrest "github.com/lablup/backend.ai/internal/api/rest/artifacts"
	"github.com/lablup/backend.ai/internal/api/validate"
)

const (
	id  = "00000000-0000-0000-0000-000000000001"
	api = "/api"
)

// TestEveryPathOfTheTagsIsRouted checks that each path of the three REST tags has a route:
// none is left to answer 404.
func TestEveryPathOfTheTagsIsRouted(t *testing.T) {
	v := validate.New()
	mux := http.NewServeMux()
	artifactregistriesrest.Mount(mux, api, struct{ artifactapi.RegistryOps }{}, v)
	artifactsrest.Mount(mux, api, struct{ artifactapi.ArtifactOps }{}, v)
	artifactrevisionsrest.Mount(mux, api, struct{ artifactapi.RevisionOps }{}, v)

	routes := []struct{ method, path string }{
		{"POST", "/v2/artifact-registries"},
		{"POST", "/v2/artifact-registries/search"},
		{"POST", "/v2/artifact-registries/search-readable"},
		{"POST", "/v2/artifact-registries/aggregate"},
		{"GET", "/v2/artifact-registries/types"},
		{"POST", "/v2/artifact-registries/partial-bulk-update"},
		{"POST", "/v2/artifact-registries/partial-bulk-purge"},
		{"GET", "/v2/artifact-registries/" + id},
		{"PATCH", "/v2/artifact-registries/" + id},
		{"POST", "/v2/artifact-registries/" + id + "/purge"},
		{"POST", "/v2/artifact-registries/" + id + "/scan"},
		{"POST", "/v2/artifact-registries/" + id + "/import-model"},
		{"GET", "/v2/artifact-registry-scans/" + id},
		{"POST", "/v2/artifacts/search"},
		{"POST", "/v2/artifacts/aggregate"},
		{"POST", "/v2/artifacts/partial-bulk-update"},
		{"POST", "/v2/artifacts/partial-bulk-delete"},
		{"POST", "/v2/artifacts/partial-bulk-restore"},
		{"POST", "/v2/artifacts/partial-bulk-purge"},
		{"GET", "/v2/artifacts/" + id},
		{"PATCH", "/v2/artifacts/" + id},
		{"POST", "/v2/artifacts/" + id + "/delete"},
		{"POST", "/v2/artifacts/" + id + "/restore"},
		{"POST", "/v2/artifacts/" + id + "/purge"},
		{"POST", "/v2/artifact-revisions/search"},
		{"POST", "/v2/artifact-revisions/partial-bulk-import"},
		{"POST", "/v2/artifact-revisions/partial-bulk-cleanup"},
		{"GET", "/v2/artifact-revisions/" + id},
		{"POST", "/v2/artifact-revisions/" + id + "/import"},
		{"POST", "/v2/artifact-revisions/" + id + "/cancel-import"},
		{"POST", "/v2/artifact-revisions/" + id + "/cleanup"},
		{"POST", "/v2/artifact-revisions/" + id + "/approve"},
		{"POST", "/v2/artifact-revisions/" + id + "/reject"},
	}
	for _, r := range routes {
		t.Run(r.method+" "+r.path, func(t *testing.T) {
			req := httptest.NewRequest(r.method, api+r.path, nil)
			_, pattern := mux.Handler(req)
			if pattern == "" {
				t.Errorf("%s %s has no route", r.method, r.path)
			}
		})
	}
}
