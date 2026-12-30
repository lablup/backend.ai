package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// oneRecipe is an Ops that answers one recipe.
type oneRecipe struct {
	recipeapi.Ops
	item recipe.Recipe
}

func (f oneRecipe) Get(context.Context, recipeentity.RecipeID) (recipe.Recipe, error) {
	return f.item, nil
}

// countedModels counts the bulk gets of the device models and the ids they name.
type countedModels struct {
	deviceModels
	calls, ids atomic.Int32
}

func (f *countedModels) BulkGet(_ context.Context, ids []devicemodelentity.DeviceModelID) (query.Partial[devicemodelentity.DeviceModelID, devicemodel.DeviceModel], error) {
	f.calls.Add(1)
	f.ids.Add(int32(len(ids)))
	var out query.Partial[devicemodelentity.DeviceModelID, devicemodel.DeviceModel]
	for _, id := range ids {
		out.Successes = append(out.Successes, devicemodel.DeviceModel{ID: id, DisplayName: "H100", Memory: "1"})
	}
	return out, nil
}

// The bubble's clock holds the wait of the batch until every id is asked, however slow the run.
func TestTheDeviceModelsOfAConditionAreReadInOneCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		model := func() devicemodelentity.DeviceModelID {
			return entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
		}
		id := entity.NewID[recipeentity.Kind](uuid.Must(uuid.NewV7()))
		item := recipe.Recipe{ID: id, Revision: recipe.SavedRevision{
			Common: &recipe.SessionSettings{},
			Configurations: []recipe.SavedConfiguration{{Configuration: recipe.Configuration{
				Name: "h100", Settings: &recipe.SessionSettings{},
				Condition: recipe.DeviceCondition{Type: recipe.ConditionNamed, DeviceModelIDs: []devicemodelentity.DeviceModelID{model(), model(), model()}},
			}}},
		}}
		models := &countedModels{}
		root := &resolver.Resolver{}
		root.UseRecipes(oneRecipe{item: item})
		root.UseDeviceModels(models)
		h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), nil)
		body, err := json.Marshal(map[string]any{"query": `{ recipe(id: "` + id.String() + `") {
			currentRevision { configurations { deviceCondition { deviceModels { displayName } } } } } }`})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := strings.Count(rec.Body.String(), `"displayName":"H100"`); got != 3 {
			t.Fatalf("%d device models in %s", got, rec.Body)
		}
		if calls, ids := models.calls.Load(), models.ids.Load(); calls != 1 || ids != 3 {
			t.Errorf("%d calls with %d ids, want 1 with 3", calls, ids)
		}
	})
}

// createdRecipe is an Ops that keeps the input of a create.
type createdRecipe struct {
	recipeapi.Ops
	in recipe.CreateInput
}

func (f *createdRecipe) Create(_ context.Context, in recipe.CreateInput) (recipe.Recipe, error) {
	f.in = in
	return recipe.Recipe{Revision: recipe.SavedRevision{Common: &recipe.SessionSettings{}}}, nil
}

func TestARecipeWrittenInTheQueryIsThatOfVariables(t *testing.T) {
	const (
		common   = `{resources: [], preopenPorts: [], environ: null}`
		override = `{preopenPorts: []}`
		small    = `0.0000001`
		long     = `0.12345678901234567890123`
	)
	mutation := func(variables, common, override, small, long string) string {
		return `mutation ` + variables + `{ createRecipe(input: {name: "r", kind: SESSION, scope: {public: true},
			commonSettings: ` + common + `,
			inputs: [{name: "a", type: NUMBER, default: ` + small + `, target: {environ: "A"}},
				{name: "b", type: NUMBER, default: ` + long + `, target: {environ: "B"}}],
			configurations: {name: "cpu", settings: ` + override + `, deviceCondition: {type: CPU}}}) { name } }`
	}
	const (
		asJSON   = `{"resources": [], "preopenPorts": [], "environ": null}`
		declared = `($c: JSON!, $o: JSON, $s: JSON, $l: JSON) `
	)
	written := map[string]struct{ query, variables string }{
		"in the query": {query: mutation("", common, override, small, long)},
		"in variables": {mutation(declared, "$c", "$o", "$s", "$l"), `{"c":` + asJSON + `,"o":{"preopenPorts":[]},"s":` + small + `,"l":` + long + `}`},
		"as defaults":  {query: mutation(`($c: JSON! = `+common+`, $o: JSON = `+override+`, $s: JSON = `+small+`, $l: JSON = `+long+`) `, "$c", "$o", "$s", "$l")},
		"a default of one item": {query: `mutation ($g: [RecipeConfigurationInput!]! = {name: "cpu", settings: ` + override + `, deviceCondition: {type: CPU}},
			$i: [RecipeInputItemInput!] = [{name: "a", type: NUMBER, default: ` + small + `, target: {environ: "A"}},
				{name: "b", type: NUMBER, default: ` + long + `, target: {environ: "B"}}]) {
			createRecipe(input: {name: "r", kind: SESSION, scope: {public: true}, commonSettings: ` + common + `,
				inputs: $i, configurations: $g}) { name } }`},
		"a whole input of one item": {query: `mutation ($in: CreateRecipeInput! = {name: "r", kind: SESSION, scope: {public: true},
			commonSettings: ` + common + `,
			inputs: [{name: "a", type: NUMBER, default: ` + small + `, target: {environ: "A"}},
				{name: "b", type: NUMBER, default: ` + long + `, target: {environ: "B"}}],
			configurations: {name: "cpu", settings: ` + override + `, deviceCondition: {type: CPU}}}) {
			createRecipe(input: $in) { name } }`},
		"inside a JSON": {mutation(`($p: JSON, $u: JSON) `, `{resources: [], preopenPorts: $p, environ: $u}`, override, small, long), `{"p":[]}`},
	}
	for name, c := range written {
		ops := &createdRecipe{}
		root := &resolver.Resolver{}
		root.UseRecipes(ops)
		h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), nil)
		variables := c.variables
		if variables == "" {
			variables = "{}"
		}
		body, err := json.Marshal(map[string]any{"query": c.query, "variables": json.RawMessage(variables)})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if ops.in.Common == nil || len(ops.in.Inputs) != 2 || len(ops.in.Configurations) != 1 {
			t.Errorf("%s: %s", name, rec.Body)
			continue
		}
		for _, v := range []struct {
			settings recipe.Settings
			want     string
		}{{ops.in.Common, `{"resources":[],"preopenPorts":[]}`}, {ops.in.Configurations[0].Settings, `{"preopenPorts":[]}`}} {
			got, err := recipe.Marshal(v.settings)
			if err != nil || string(got) != v.want {
				t.Errorf("%s: settings = %s, %v, want %s", name, got, err, v.want)
			}
		}
		if a, b := string(ops.in.Inputs[0].Default), string(ops.in.Inputs[1].Default); a != small || b != long {
			t.Errorf("%s: defaults = %s, %s", name, a, b)
		}
	}
}

// A list written in the query where an object or a value is read is what the same list in a
// variable is, not a value left out.
func TestAnEmptyListWrittenInTheQueryIsNotLeftOut(t *testing.T) {
	create := func(variables, settings, def, sent string) (recipe.CreateInput, string) {
		ops := &createdRecipe{}
		root := &resolver.Resolver{}
		root.UseRecipes(ops)
		h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), nil)
		q := `mutation ` + variables + `{ createRecipe(input: {name: "r", kind: SESSION, scope: {public: true}, commonSettings: {},
			inputs: [{name: "a", type: TEXT, default: ` + def + `, target: {environ: "A"}}],
			configurations: [{name: "cpu", settings: ` + settings + `, deviceCondition: {type: CPU}}]}) { name } }`
		body, err := json.Marshal(map[string]any{"query": q, "variables": json.RawMessage(sent)})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		// The position of the error differs with the text of the query.
		var out response
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("body %q: %v", rec.Body, err)
		}
		messages := ""
		for _, e := range out.Errors {
			messages += e.Message + "; "
		}
		return ops.in, messages
	}
	for name, c := range map[string]struct{ settings, def string }{
		"settings": {`[]`, `"x"`},
		"default":  {`{}`, `[]`},
	} {
		written, writtenBody := create("", c.settings, c.def, `{}`)
		sent, sentBody := create(`($s: JSON, $d: JSON) `, "$s", "$d", `{"s":`+c.settings+`,"d":`+c.def+`}`)
		if writtenBody != sentBody {
			t.Errorf("%s: in the query %s, in variables %s", name, writtenBody, sentBody)
		}
		if len(written.Inputs) != len(sent.Inputs) || len(written.Inputs) == 1 && string(written.Inputs[0].Default) != string(sent.Inputs[0].Default) {
			t.Errorf("%s: inputs %+v differ from %+v", name, written.Inputs, sent.Inputs)
		}
	}
}

// A variable the request gives is the value given, whatever default the variable declares.
func TestAGivenVariableIsNotReplacedByItsDefault(t *testing.T) {
	create := func(variables, common, settings, def, sent string) string {
		ops := &createdRecipe{}
		root := &resolver.Resolver{}
		root.UseRecipes(ops)
		h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), nil)
		q := `mutation ` + variables + `{ createRecipe(input: {name: "r", kind: SESSION, scope: {public: true}, commonSettings: ` + common + `,
			inputs: [{name: "a", type: NUMBER, default: ` + def + `, target: {environ: "A"}}],
			configurations: [{name: "cpu", settings: ` + settings + `, deviceCondition: {type: CPU}}]}) { name } }`
		body, err := json.Marshal(map[string]any{"query": q, "variables": json.RawMessage(sent)})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var out response
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("body %q: %v", rec.Body, err)
		}
		got := ""
		for _, e := range out.Errors {
			got += e.Message + "; "
		}
		if len(ops.in.Inputs) == 1 && len(ops.in.Configurations) == 1 {
			got += "default " + string(ops.in.Inputs[0].Default)
			if s := ops.in.Configurations[0].Settings; s != nil {
				raw, err := recipe.Marshal(s)
				if err != nil {
					t.Fatal(err)
				}
				got += " settings " + string(raw)
			}
		}
		return got
	}
	for name, c := range map[string]struct{ declared, settings, def, sent string }{
		"a number with an exponent": {`$v: JSON = 0.0000001`, `{}`, `$v`, `{"v":1e-7}`},
		"null in a JSON":            {`$v: JSON = []`, `{preopenPorts: $v}`, `1`, `{"v":null}`},
		"null in an object":         {`$v: JSON = {preopenPorts: []}`, `$v`, `1`, `{"v":{"preopenPorts":null}}`},
	} {
		declared, _, _ := strings.Cut(c.declared, " = ")
		got := create(`(`+c.declared+`) `, `{}`, c.settings, c.def, c.sent)
		want := create(`(`+declared+`) `, `{}`, c.settings, c.def, c.sent)
		if got != want {
			t.Errorf("%s: with a default %q, without %q", name, got, want)
		}
	}
	// A nullable variable with a default fills the required settings; a null given in it does not.
	if got := create(`($v: JSON = {}) `, `$v`, `{}`, `1`, `{"v":null}`); got != "common: the settings are a JSON object; " {
		t.Errorf("null common settings: %q", got)
	}
}

// A number of a variable inside a JSON literal is written as the same number in the query is.
func TestTheNumbersOfAVariableInsideAJSONAreThoseOfTheQuery(t *testing.T) {
	const (
		// An integer a float64 does not hold, one over int64 and a long decimal.
		big  = `9007199254740993`
		over = `12345678901234567890123`
		long = `0.12345678901234567890123`
		// The settings keep a decimal of a model definition as a float64.
		rounded = `0.12345678901234568`
	)
	settings := func(kind, variables, common, sent string) string {
		ops := &createdRecipe{}
		root := &resolver.Resolver{}
		root.UseRecipes(ops)
		h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), nil)
		q := `mutation ` + variables + `{ createRecipe(input: {name: "r", kind: ` + kind + `, scope: {public: true},
			commonSettings: ` + common + `,
			configurations: [{name: "cpu", deviceCondition: {type: CPU}}]}) { name } }`
		body, err := json.Marshal(map[string]any{"query": q, "variables": json.RawMessage(sent)})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if ops.in.Common == nil {
			t.Fatalf("%s: %s", common, rec.Body)
		}
		raw, err := recipe.Marshal(ops.in.Common)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	for name, c := range map[string]struct{ kind, declared, inVariables, written, sent, want string }{
		"a list of numbers": {
			kind: "SESSION", declared: `($p: JSON) `,
			inVariables: `{preopenPorts: $p}`, written: `{preopenPorts: [8080, 8081]}`,
			sent: `{"p":[8080,8081]}`, want: `{"preopenPorts":[8080,8081]}`,
		},
		"numbers a float64 does not hold": {
			kind: "MODEL_DEPLOYMENT", declared: `($b: JSON, $l: JSON, $o: JSON) `,
			inVariables: `{initialRevision: {modelDefinition: {a: $b, b: $l, c: $o}}}`,
			written:     `{initialRevision: {modelDefinition: {a: ` + big + `, b: ` + long + `, c: {d: [` + big + `, ` + long + `]}}}}`,
			sent:        `{"b":` + big + `,"l":` + long + `,"o":{"d":[` + big + `,` + long + `]}}`,
			want: `{"initialRevision":{"modelDefinition":{"a":` + big + `,"b":` + rounded +
				`,"c":{"d":[` + big + `,` + rounded + `]}}}}`,
		},
		// The GraphQL validation rejects such an integer written in the query.
		"an integer over int64 in a variable": {
			kind: "MODEL_DEPLOYMENT", declared: `($b: JSON) `,
			inVariables: `{initialRevision: {modelDefinition: {a: $b}}}`,
			sent:        `{"b":` + over + `}`,
			want:        `{"initialRevision":{"modelDefinition":{"a":` + over + `}}}`,
		},
	} {
		sent := settings(c.kind, c.declared, c.inVariables, c.sent)
		t.Logf("%s: %s", name, sent)
		if sent != c.want {
			t.Errorf("%s: in variables %s, want %s", name, sent, c.want)
		}
		if c.written == "" {
			continue
		}
		if written := settings(c.kind, "", c.written, `{}`); written != c.want {
			t.Errorf("%s: in the query %s, want %s", name, written, c.want)
		}
	}
}

func TestAnEmptyTargetOfAnInputIsRejected(t *testing.T) {
	for field, typ := range map[string]string{"environ": "TEXT", "mountDestination": "VFOLDER"} {
		ops := &createdRecipe{}
		root := &resolver.Resolver{}
		root.UseRecipes(ops)
		h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), nil)
		body, err := json.Marshal(map[string]any{"query": `mutation { createRecipe(input: {name: "r", kind: SESSION,
			scope: {public: true}, commonSettings: {},
			inputs: [{name: "a", type: ` + typ + `, target: {` + field + `: ""}}],
			configurations: [{name: "cpu", deviceCondition: {type: CPU}}]}) { name } }`})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		t.Logf("%s: %s", field, rec.Body)
		if ops.in.Common != nil || !strings.Contains(rec.Body.String(), `"errors"`) || !strings.Contains(rec.Body.String(), "min") {
			t.Errorf("%s: %s", field, rec.Body)
		}
	}
}
