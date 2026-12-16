package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/deploymentrevisionpresetapi"
	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/api/modelcardapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/modelcard"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// fakeModelCards answers the operations of a model card a test sets; a call to another panics.
type fakeModelCards struct {
	modelcardapi.Ops
	createErr error
}

func (f fakeModelCards) Create(_ context.Context, in modelcard.CreateInput) (modelcard.ModelCard, error) {
	return modelcard.ModelCard{ID: entity.NewID[entity.ModelCardKind](uuid.Must(uuid.NewV7())), Name: in.Name, ProjectID: in.ProjectID, VFolderID: in.VFolderID, AccessLevel: modelcard.AccessInternal}, f.createErr
}

func (f fakeModelCards) GlobalSearch(context.Context, modelcard.SearchInput) (query.Result[modelcard.ModelCard], error) {
	return query.Result[modelcard.ModelCard]{Items: []modelcard.ModelCard{{Name: "one", AccessLevel: modelcard.AccessPublic}}, Total: 1}, nil
}

// fakeDeploymentPresets answers the operations of a preset a test sets; a call to another panics.
type fakeDeploymentPresets struct {
	deploymentrevisionpresetapi.Ops
}

func (fakeDeploymentPresets) Create(_ context.Context, in deploymentrevisionpreset.CreateInput) (deploymentrevisionpreset.Preset, error) {
	return deploymentrevisionpreset.Preset{
		ID: entity.NewID[entity.DeploymentPresetKind](uuid.Must(uuid.NewV7())), Name: in.Name, ClusterMode: deploymentrevisionpreset.ClusterSingleNode,
		Rank: 100, Slots: in.Slots,
	}, nil
}

func (fakeDeploymentPresets) PublicSearch(context.Context, deploymentrevisionpreset.SearchInput) (query.Result[deploymentrevisionpreset.Preset], error) {
	return query.Result[deploymentrevisionpreset.Preset]{Items: []deploymentrevisionpreset.Preset{{Name: "small", ClusterMode: deploymentrevisionpreset.ClusterSingleNode}}, Total: 1}, nil
}

// unusedDomains stand for the domain Ops, which these queries do not call.
type unusedDomains struct{ domainapi.Ops }

type unusedRegistries struct{ domainapi.RegistryOps }

// run posts the query to a resolver whose model card and preset Ops are the fakes.
func run(t *testing.T, query string, variables map[string]any) response {
	t.Helper()
	res, err := resolver.New(domainapi.Stores{Domains: unusedDomains{}, Registries: unusedRegistries{}}, &historyapitest.Fake{})
	if err != nil {
		t.Fatal(err)
	}
	res.UseModelCards(fakeModelCards{})
	res.UseDeploymentRevisionPresets(fakeDeploymentPresets{})
	return postModelCard(t, res, query, variables)
}

func postModelCard(t *testing.T, res *resolver.Resolver, query string, variables map[string]any) response {
	t.Helper()
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res).ServeHTTP(rec, req)
	var out response
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	return out
}

// The fields of this Story answer from the Ops and no longer answer `not-implemented`.
func TestPresetAndModelCardFieldsAreServed(t *testing.T) {
	t.Run("an admin creates a preset", func(t *testing.T) {
		out := run(t, `mutation($i: CreateDeploymentRevisionPresetInput!) { adminCreateDeploymentRevisionPreset(input: $i) { name rank clusterMode } }`,
			map[string]any{"i": map[string]any{"runtimeVariantId": uuid.Must(uuid.NewV7()).String(), "imageId": uuid.Must(uuid.NewV7()).String(), "name": "small", "resourceSlots": []any{map[string]any{"slotName": "cpu", "quantity": "4"}}}})
		wantOK(t, out)
		got := node(t, out, "adminCreateDeploymentRevisionPreset")
		if got["name"] != "small" || got["clusterMode"] != "SINGLE_NODE" {
			t.Fatalf("preset = %v", got)
		}
	})
	t.Run("a user reads the public presets", func(t *testing.T) {
		out := run(t, `query { publicDeploymentRevisionPresets { totalCount items { name } } }`, nil)
		wantOK(t, out)
		if got := node(t, out, "publicDeploymentRevisionPresets"); got["totalCount"] != float64(1) {
			t.Fatalf("page = %v", got)
		}
	})
	t.Run("a model card is created", func(t *testing.T) {
		out := run(t, `mutation($i: CreateModelCardInput!) { createModelCard(input: $i) { name accessLevel } }`,
			map[string]any{"i": map[string]any{"projectId": uuid.Must(uuid.NewV7()).String(), "vfolderId": uuid.Must(uuid.NewV7()).String(), "name": "card"}})
		wantOK(t, out)
		if got := node(t, out, "createModelCard"); got["name"] != "card" || got["accessLevel"] != "INTERNAL" {
			t.Fatalf("model card = %v", got)
		}
	})
	t.Run("an admin searches the model cards", func(t *testing.T) {
		out := run(t, `query { adminModelCards { totalCount items { name accessLevel } } }`, nil)
		wantOK(t, out)
	})
	t.Run("a taken name answers a conflict", func(t *testing.T) {
		res, err := resolver.New(domainapi.Stores{Domains: unusedDomains{}, Registries: unusedRegistries{}}, &historyapitest.Fake{})
		if err != nil {
			t.Fatal(err)
		}
		res.UseModelCards(fakeModelCards{createErr: errcode.NewEntity(modelcard.Type(), errcode.Create, errcode.Conflict)})
		out := postModelCard(t, res, `mutation($i: CreateModelCardInput!) { createModelCard(input: $i) { name } }`,
			map[string]any{"i": map[string]any{"projectId": uuid.Must(uuid.NewV7()).String(), "vfolderId": uuid.Must(uuid.NewV7()).String(), "name": "card"}})
		if len(out.Errors) != 1 || out.Errors[0].Extensions["code"] != "model-card_create_conflict" {
			t.Fatalf("errors = %+v", out.Errors)
		}
	})
}
