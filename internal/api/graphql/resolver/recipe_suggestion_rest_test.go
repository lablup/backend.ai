package resolver_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	recipesrest "github.com/lablup/backend.ai/internal/api/rest/recipes"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// suggestionAnswer is the suggestions of one API as lines of ids and values in the order
// answered, so that the two APIs are compared whatever they call a field.
type suggestionAnswer struct {
	lines []string
	code  string
}

type suggestionRow struct {
	group, configuration, device any
	verified, startsNow          any
	waits, inputs                []any
	reasons                      []map[string]any
}

func (r suggestionRow) line() string {
	waits := strings.ToLower(fmt.Sprint(r.waits))
	out := fmt.Sprint(r.group, r.configuration, r.device, r.verified, r.startsNow, waits, r.inputs)
	for _, v := range r.reasons {
		out += fmt.Sprint(" ", strings.ToLower(fmt.Sprint(v["type"])), v["message"], v["memory"], v["paths"])
	}
	return out
}

func field(v any, path ...string) any {
	for _, k := range path {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	return v
}

func items(v any) []any {
	out, _ := v.([]any)
	return out
}

func reasonsOf(v any) []map[string]any {
	var out []map[string]any
	for _, r := range items(v) {
		out = append(out, r.(map[string]any))
	}
	return out
}

const restQuery = `query($in: RecipeSuggestionsInput!) { recipeSuggestions(input: $in) {
	suggestions { resourceGroup { entityId } configuration { fieldId } deviceModel { entityId } verified startsNow waits inputsToChoose }
	exclusions { resourceGroup { entityId } configuration { fieldId } deviceModel { entityId } reasons { type message memory paths } } } }`

// postJSON posts the body and returns the answer and whether its status is 200.
func postJSON(ctx context.Context, h http.Handler, path string, body any) (map[string]any, bool, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, false, err
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var out map[string]any
	err = json.Unmarshal(w.Body.Bytes(), &out)
	return out, w.Code == http.StatusOK, err
}

func graphQLSuggestions(ctx context.Context, t *testing.T, h http.Handler, in map[string]any) suggestionAnswer {
	t.Helper()
	gqlIn := map[string]any{}
	for k, v := range in {
		parts := strings.Split(k, "_")
		if len(parts) == 2 {
			k = parts[0] + "Id"
		}
		gqlIn[k] = v
	}
	body, _, err := postJSON(ctx, h, "/", map[string]any{"query": restQuery, "variables": map[string]any{"in": gqlIn}})
	require.NoError(t, err)
	if errs := items(body["errors"]); len(errs) > 0 {
		return suggestionAnswer{code: fmt.Sprint(field(errs[0], "extensions", "code"))}
	}
	var out suggestionAnswer
	for _, list := range []string{"suggestions", "exclusions"} {
		for _, v := range items(field(body, "data", "recipeSuggestions", list)) {
			out.lines = append(out.lines, suggestionRow{
				group: field(v, "resourceGroup", "entityId"), configuration: field(v, "configuration", "fieldId"),
				device: field(v, "deviceModel", "entityId"), verified: field(v, "verified"), startsNow: field(v, "startsNow"),
				waits: items(field(v, "waits")), inputs: items(field(v, "inputsToChoose")), reasons: reasonsOf(field(v, "reasons")),
			}.line())
		}
	}
	return out
}

func restSuggestions(ctx context.Context, t *testing.T, h http.Handler, in map[string]any) suggestionAnswer {
	t.Helper()
	body, ok, err := postJSON(ctx, h, "/v2/recipes/suggestions", in)
	require.NoError(t, err)
	if !ok {
		return suggestionAnswer{code: fmt.Sprint(body["error_code"])}
	}
	var out suggestionAnswer
	for _, list := range []string{"suggestions", "exclusions"} {
		for _, v := range items(body[list]) {
			out.lines = append(out.lines, suggestionRow{
				group: field(v, "resource_group_id"), configuration: field(v, "configuration_id"),
				device: field(v, "device_model_id"), verified: field(v, "verified"), startsNow: field(v, "starts_now"),
				waits: items(field(v, "waits")), inputs: items(field(v, "inputs_to_choose")), reasons: reasonsOf(field(v, "reasons")),
			}.line())
		}
	}
	return out
}

// Both APIs answer the same suggestions and the same error codes to the same input.
func compareSuggestionAPIs(ctx context.Context, t *testing.T, graphQL http.Handler, w suggestionWorld) {
	t.Helper()
	mux := http.NewServeMux()
	recipesrest.Mount(mux, "", recipesrest.Ops{Recipes: w.recipes}, validate.New())
	outsider := requestctx.ActorUser{ID: w.outsider, Role: rbac.User}
	project := w.project.UUID()
	for name, c := range map[string]struct {
		ctx  context.Context
		in   map[string]any
		code string
	}{
		"suggestions and exclusions": {ctx: ctx, in: map[string]any{"recipe_id": w.recipe, "project_id": project}},
		"two targets":                {ctx: ctx, in: map[string]any{"recipe_id": w.recipe, "project_id": project, "deployment_id": uuid.Must(uuid.NewV7())}, code: "bad-request"},
		"no replica":                 {ctx: ctx, in: map[string]any{"recipe_id": w.recipe, "project_id": project, "replicas": 0}, code: "bad-request"},
		"no recipe":                  {ctx: ctx, in: map[string]any{"recipe_id": uuid.Must(uuid.NewV7()), "project_id": project}, code: "not-found"},
		"forbidden": {
			ctx: requestctx.WithActor(ctx, requestctx.UserActor(outsider, outsider)),
			in:  map[string]any{"recipe_id": w.recipe, "project_id": project}, code: "forbidden",
		},
	} {
		gql, rest := graphQLSuggestions(c.ctx, t, graphQL, c.in), restSuggestions(c.ctx, t, mux, c.in)
		require.Equal(t, gql, rest, name)
		if c.code == "" {
			require.NotEmpty(t, rest.lines, name)
			// The named configuration g0 is suggested in its group first; the exclusions start with
			// the default group.
			require.True(t, strings.HasPrefix(rest.lines[1], w.first.String()), strings.Join(rest.lines, "\n"))
		} else {
			require.Contains(t, rest.code, c.code, name)
		}
	}
}
