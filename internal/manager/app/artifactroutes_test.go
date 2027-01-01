package app_test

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
	artifactRouteID     = "00000000-0000-0000-0000-000000000001"
	artifactRoutePrefix = "/api"
)

// TestEveryPathOfTheTagsIsRouted checks that each path of the three REST tags has a route:
// none is left to answer 404.
func TestEveryPathOfTheTagsIsRouted(t *testing.T) {
	t.Parallel()
	v := validate.New()
	mux := http.NewServeMux()
	artifactregistriesrest.Mount(mux, artifactRoutePrefix, struct{ artifactapi.RegistryOps }{}, v)
	artifactsrest.Mount(mux, artifactRoutePrefix, struct{ artifactapi.ArtifactOps }{}, v)
	artifactrevisionsrest.Mount(mux, artifactRoutePrefix, struct{ artifactapi.RevisionOps }{}, v)

	routes := []struct{ method, path string }{
		{"POST", "/v2/artifact-registries"},
		{"POST", "/v2/artifact-registries/search"},
		{"POST", "/v2/artifact-registries/readable/search"},
		{"POST", "/v2/artifact-registries/aggregate"},
		{"GET", "/v2/artifact-registries/types"},
		{"POST", "/v2/artifact-registries/partial-bulk-update"},
		{"POST", "/v2/artifact-registries/partial-bulk-purge"},
		{"GET", "/v2/artifact-registries/" + artifactRouteID},
		{"PATCH", "/v2/artifact-registries/" + artifactRouteID},
		{"POST", "/v2/artifact-registries/" + artifactRouteID + "/purge"},
		{"POST", "/v2/artifact-registries/" + artifactRouteID + "/scan"},
		{"POST", "/v2/artifact-registries/" + artifactRouteID + "/import-model"},
		{"GET", "/v2/artifact-registry-scans/" + artifactRouteID},
		{"POST", "/v2/artifacts/search"},
		{"POST", "/v2/artifacts/aggregate"},
		{"POST", "/v2/artifacts/partial-bulk-update"},
		{"POST", "/v2/artifacts/partial-bulk-delete"},
		{"POST", "/v2/artifacts/partial-bulk-restore"},
		{"POST", "/v2/artifacts/partial-bulk-purge"},
		{"GET", "/v2/artifacts/" + artifactRouteID},
		{"PATCH", "/v2/artifacts/" + artifactRouteID},
		{"POST", "/v2/artifacts/" + artifactRouteID + "/delete"},
		{"POST", "/v2/artifacts/" + artifactRouteID + "/restore"},
		{"POST", "/v2/artifacts/" + artifactRouteID + "/purge"},
		{"POST", "/v2/artifact-revisions/search"},
		{"POST", "/v2/artifact-revisions/partial-bulk-import"},
		{"POST", "/v2/artifact-revisions/partial-bulk-cleanup"},
		{"GET", "/v2/artifact-revisions/" + artifactRouteID},
		{"POST", "/v2/artifact-revisions/" + artifactRouteID + "/import"},
		{"POST", "/v2/artifact-revisions/" + artifactRouteID + "/cancel-import"},
		{"POST", "/v2/artifact-revisions/" + artifactRouteID + "/cleanup"},
		{"POST", "/v2/artifact-revisions/" + artifactRouteID + "/approve"},
		{"POST", "/v2/artifact-revisions/" + artifactRouteID + "/reject"},
	}
	for _, r := range routes {
		t.Run(r.method+" "+r.path, func(t *testing.T) {
			req := httptest.NewRequest(r.method, artifactRoutePrefix+r.path, nil)
			_, pattern := mux.Handler(req)
			if pattern == "" {
				t.Errorf("%s %s has no route", r.method, r.path)
			}
		})
	}
}
