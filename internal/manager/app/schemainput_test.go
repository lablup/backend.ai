package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/vektah/gqlparser/v2/ast"
	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/secret"
	containerregistryservice "github.com/lablup/backend.ai/internal/service/containerregistry"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
	vfolderservice "github.com/lablup/backend.ai/internal/service/vfolder"
	entityextstore "github.com/lablup/backend.ai/internal/store/api/entityext"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// The schema input test sends every field of every filter and order input of the GraphQL schema
// and of the REST API, one at a time, through the handlers of the manager as the routes
// assemble them, and checks that the field is accepted.
//
// The stores have no database: a request that the conversion of the resolver or the handler
// accepts reaches a store and fails there (a panic of the missing pool, or an error), and a
// request that they reject answers a bad request with the error code of its entity. The test
// runs under `go test -short`.
//
// A field the API rejects today is in schemaInputExclusions, grouped by entity. The test fails
// for a rejected field that is not in the list, and for a listed field that is accepted: take
// it out of the list when the entity accepts it.

const (
	adminGQLPath = apiPrefix + "/admin/gql"
	openAPIPath  = "../../../api/openapi.yaml"
)

// superadminAuth authenticates every request as a superadmin.
type superadminAuth struct{}

func (superadminAuth) Authenticate(*http.Request) (requestctx.ActorUser, error) {
	return requestctx.ActorUser{Role: rbac.Superadmin}, nil
}

// noDBHandler assembles the stores of every entity over a pool that is not open, the routes
// and the GraphQL schema as Start does, and returns the schema and the handler.
func noDBHandler(t *testing.T) (*ast.Schema, http.Handler) {
	t.Helper()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	var closed *pgxpool.Pool
	wk, err := wakeup.New(closed, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ext, err := entityextstore.NewNotifier(closed, 0)
	if err != nil {
		t.Fatal(err)
	}
	regs, err := newRegistries()
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secret.NewPool(nil, secret.ProviderPlain)
	if err != nil {
		t.Fatal(err)
	}
	st, err := newStores(storeDeps{
		pools:             db.NewPools(closed, nil, nil, ""),
		gate:              rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
		positions:         writepos.New(),
		wake:              wk,
		entityExtNotifier: ext,
		registries:        regs.switchables(),
		secrets:           secrets,
		metrics: struct {
			metricpresetservice.MetricStore
		}{},
		registry:       containerregistryservice.New(containerregistryservice.Options{}),
		storageProxies: &vfolderservice.Registry{},
	})
	if err != nil {
		t.Fatal(err)
	}
	h, err := newHandler(st, superadminAuth{}, nil, resolver.Options{})
	if err != nil {
		t.Fatal(err)
	}
	root, err := rootResolver(st, resolver.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return gen.NewExecutableSchema(gen.Config{Resolvers: root}).Schema(), h
}

// outcome is what one cell did: rejected with msg, or accepted.
type outcome struct {
	rejected bool
	msg      string
	where    string
	// bad is the message of the input validation when the sample itself was invalid.
	bad string
}

// result records the outcome of every cell, by key. A cell is rejected when any request that
// carries it is rejected.
type result map[string]outcome

func (r result) add(key string, o outcome) {
	if cur, ok := r[key]; ok && cur.rejected {
		return
	}
	r[key] = o
}

// entityOf is the entity of a filter or order type: its name without the Admin, Scoped and My
// prefix and the Filter, OrderBy and AggregateOrderBy suffix.
func entityOf(typeName string) string {
	name := typeName
	for _, p := range []string{"Admin", "Scoped", "My"} {
		name = strings.TrimPrefix(name, p)
	}
	for _, s := range []string{"AggregateOrderBy", "OrderBy", "Filter"} {
		name = strings.TrimSuffix(name, s)
	}
	return name
}

func cellKey(api, typeName string, path []string) string {
	return api + " " + typeName + "." + strings.Join(path, ".")
}

func isInputType(t *inType) bool {
	return t.kind == kindObject && (strings.HasSuffix(t.name, "Filter") || strings.HasSuffix(t.name, "OrderBy"))
}

// graphqlOutcomes runs the cells of every filter and order argument of the fields of Query.
func graphqlOutcomes(t *testing.T, schema *ast.Schema, h http.Handler) result {
	t.Helper()
	g := gqlTypes{schema: schema, memo: map[string]*inType{}}
	res := result{}
	for _, f := range schema.Query.Fields {
		if strings.HasPrefix(f.Name, "__") {
			continue
		}
		for _, arg := range f.Arguments {
			at := g.typ(arg.Type)
			elem := at
			isList := at.kind == kindList
			if isList {
				elem = at.elem
			}
			if !isInputType(elem) {
				continue
			}
			for _, c := range cells(elem, nil) {
				decls := []string{"$" + arg.Name + ": " + arg.Type.String()}
				args := []string{arg.Name + ": $" + arg.Name}
				for _, other := range f.Arguments {
					if other.Name == arg.Name || !other.Type.NonNull || other.DefaultValue != nil {
						continue
					}
					decls = append(decls, "$"+other.Name+": "+other.Type.String())
					args = append(args, other.Name+": $"+other.Name)
				}
				q := "query(" + strings.Join(decls, ", ") + ") { " + f.Name + "(" + strings.Join(args, ", ") + ")"
				if def := schema.Types[f.Type.Name()]; def != nil && (def.Kind == ast.Object || def.Kind == ast.Interface || def.Kind == ast.Union) {
					q += " { __typename }"
				}
				q += " }"
				o := firstAccepted(c.vals, func(val map[string]any) outcome {
					var value any = val
					if isList {
						value = []any{val}
					}
					vars := map[string]any{arg.Name: value}
					for _, other := range f.Arguments {
						if other.Name != arg.Name && other.Type.NonNull && other.DefaultValue == nil {
							vars[other.Name] = sample(g.typ(other.Type), 0)
						}
					}
					return runGraphQL(t, h, q, vars)
				})
				o.where = "Query." + f.Name
				res.add(cellKey("gql", elem.name, c.path), o)
			}
		}
	}
	return res
}

// runGraphQL sends one request. An error whose code is a bad request of an entity is a
// rejection; a bad request of the request itself (the code of the input validation) means the
// sample is wrong and fails the test.
func runGraphQL(t *testing.T, h http.Handler, q string, vars map[string]any) outcome {
	t.Helper()
	o := sendGraphQL(t, h, q, vars)
	if o.rejected && strings.Contains(o.msg, createdAtRule) {
		withCreatedAt(vars, "createdAt")
		o = sendGraphQL(t, h, q, vars)
	}
	return o
}

// createdAtRule is the message of an aggregate that needs a createdAt condition: the cells of
// the filter and of the order are sent with one.
const createdAtRule = "needs a createdAt condition"

func withCreatedAt(vars map[string]any, field string) {
	f, _ := vars["filter"].(map[string]any)
	if f == nil {
		f = map[string]any{}
	}
	f[field] = map[string]any{"after": sampleTime}
	vars["filter"] = f
}

func sendGraphQL(t *testing.T, h http.Handler, q string, vars map[string]any) outcome {
	t.Helper()
	body, err := json.Marshal(map[string]any{"query": q, "variables": vars})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, adminGQLPath, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out struct {
		Errors []struct {
			Message    string `json:"message"`
			Extensions struct {
				Code string `json:"code"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q is not JSON: %v", rec.Body.String(), err)
	}
	for _, e := range out.Errors {
		if !strings.HasSuffix(e.Extensions.Code, "_bad-request") {
			continue
		}
		if strings.HasPrefix(e.Extensions.Code, "request_") || e.Extensions.Code == "" {
			return outcome{bad: e.Extensions.Code + " " + e.Message + "\nrequest " + string(body)}
		}
		return outcome{rejected: true, msg: e.Message}
	}
	return outcome{}
}

// restOutcomes runs the cells of the filter and order_by of every JSON POST body of the API.
func restOutcomes(t *testing.T, h http.Handler) result {
	t.Helper()
	raw, err := os.ReadFile(openAPIPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	r := restTypes{schemas: schemas, memo: map[string]*inType{}}
	paths := doc["paths"].(map[string]any)
	res := result{}
	for _, p := range sortedKeys(paths) {
		post, ok := paths[p].(map[string]any)["post"].(map[string]any)
		if !ok {
			continue
		}
		rb, ok := post["requestBody"].(map[string]any)
		if !ok {
			continue
		}
		js, ok := rb["content"].(map[string]any)["application/json"].(map[string]any)
		if !ok {
			continue
		}
		body := r.typ(js["schema"].(map[string]any))
		for _, f := range body.fields {
			ft, isList := f.typ, false
			if ft.kind == kindList {
				ft, isList = ft.elem, true
			}
			if !isInputType(ft) {
				continue
			}
			for _, c := range cells(ft, nil) {
				o := firstAccepted(c.vals, func(val map[string]any) outcome {
					var value any = val
					if isList {
						value = []any{val}
					}
					doc := map[string]any{f.name: value}
					for _, other := range body.fields {
						if other.required && other.name != f.name {
							doc[other.name] = sample(other.typ, 0)
						}
					}
					return runREST(t, h, p, doc)
				})
				o.where = "POST " + p
				res.add(cellKey("rest", ft.name, c.path), o)
			}
		}
	}
	return res
}

func runREST(t *testing.T, h http.Handler, path string, doc map[string]any) outcome {
	t.Helper()
	o := sendREST(t, h, path, doc)
	if o.rejected && strings.Contains(o.msg, createdAtRule) {
		withCreatedAt(doc, "created_at")
		o = sendREST(t, h, path, doc)
	}
	return o
}

func sendREST(t *testing.T, h http.Handler, path string, doc map[string]any) outcome {
	t.Helper()
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	url := apiPrefix + regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(path, sampleUUID)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		return outcome{}
	}
	var problem struct {
		Code string `json:"error_code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil {
		t.Fatalf("body %q is not JSON: %v", rec.Body.String(), err)
	}
	if strings.HasPrefix(problem.Code, "request_") || problem.Code == "" {
		return outcome{bad: problem.Code + " " + problem.Msg + "\nrequest " + string(body)}
	}
	return outcome{rejected: true, msg: problem.Msg}
}

// firstAccepted sends the values in turn and returns the outcome of the first one that is not
// rejected, or of the last one.
func firstAccepted(vals []map[string]any, send func(map[string]any) outcome) outcome {
	var o outcome
	for _, v := range vals {
		o = send(v)
		if !o.rejected {
			return o
		}
	}
	return o
}

// covered reports whether a listed key is the key or a prefix of it at a path boundary.
func covered(listed, key string) bool {
	return key == listed || strings.HasPrefix(key, listed+".")
}

func TestSchemaInputsAreAccepted(t *testing.T) {
	schema, h := noDBHandler(t)
	got := graphqlOutcomes(t, schema, h)
	for k, v := range restOutcomes(t, h) {
		got[k] = v
	}
	var listed []string
	for _, list := range schemaInputExclusions() {
		listed = append(listed, list...)
	}
	keys := make([]string, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	badSeen := map[string]bool{}
	accepted := map[string][]string{}
	for _, k := range keys {
		o := got[k]
		by := slices.IndexFunc(listed, func(l string) bool { return covered(l, k) })
		switch {
		case o.bad != "":
			if !badSeen[o.where] {
				badSeen[o.where] = true
				t.Errorf("the sample of %s is not valid: %s", o.where, o.bad)
			}
		case o.rejected && by < 0:
			t.Errorf("%s is rejected (%s: %s): fix the entity, or list the field in schemaInputExclusions", k, o.where, o.msg)
		case !o.rejected && by >= 0:
			accepted[listed[by]] = append(accepted[listed[by]], k)
		}
	}
	for _, l := range listed {
		if cs := accepted[l]; len(cs) > 0 {
			t.Errorf("%s is listed in schemaInputExclusions but %d of its fields are accepted, such as %s: take it out, or list the fields that are rejected", l, len(cs), cs[0])
		}
		if !slices.ContainsFunc(keys, func(k string) bool { return covered(l, k) }) {
			t.Errorf("%s is in schemaInputExclusions but is no field of the schema: take it out", l)
		}
	}
}

// Every entity group of the list names the entity of the fields it holds.
func TestSchemaInputExclusionsAreGroupedByEntity(t *testing.T) {
	for entity, list := range schemaInputExclusions() {
		if !slices.IsSorted(list) {
			t.Errorf("%s: keep the list sorted", entity)
		}
		for _, k := range list {
			typeName := strings.SplitN(strings.SplitN(k, " ", 2)[1], ".", 2)[0]
			if entityOf(typeName) != entity {
				t.Errorf("%s is listed under %s", k, entity)
			}
		}
	}
}
