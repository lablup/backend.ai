package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/vektah/gqlparser/v2/ast"
	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/secret"
	containerregistryservice "github.com/lablup/backend.ai/internal/service/containerregistry"
	vfolderservice "github.com/lablup/backend.ai/internal/service/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	entityextstore "github.com/lablup/backend.ai/internal/store/api/entityext"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/pipeline/checktx"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// The schema input test sends every field of every filter and order input of the GraphQL schema
// and of the REST API, one at a time, through the handlers of the manager as the routes
// assemble them, and checks that the field is accepted.
//
// Each request runs under checktx.With: the pipeline opens no transaction and makes no gate
// decision, and a statement fails with checktx.Err. A request that the resolver or the handler
// rejects, or that the store rejects while it builds the search statement, answers a bad request
// with the error code of its entity. A request that is accepted reaches the search statement
// (checktx.Reached) and fails with checktx.Err. A request that fails with checktx.Err before the
// search statement ran a statement of its own first, and fails the test. The test runs under
// `go test -short`.
//
// The check stops at the first search statement of a request: a store that builds a second
// search frame after the first (the history search builds the statement of the scope of a record
// and then its own) has the later conditions unchecked.
//
// A field the API rejects today is in schemaInputExclusions, grouped by entity. The test fails
// for a rejected field that is not in the list, and for a listed field that is accepted: take
// it out of the list when the entity accepts it. A field the test has no valid value for is in
// schemaInputSampleGaps, and an operation whose store cannot be taken as far as the search
// statement without a database is in readsBeforeCheck: the results of such an operation that end
// with checktx.Err before the mark are skipped, and an accepted or rejected result is judged like
// any other.

// schemaInputExportSlots lets every request of the test run at once: the test sends them in parallel.
const schemaInputExportSlots = 1 << 12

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
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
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
	exporter, err := exportapi.New(exportapi.Options{MaxConcurrent: schemaInputExportSlots})
	if err != nil {
		t.Fatal(err)
	}
	st, err := newStores(storeDeps{
		env: pipeline.Env{
			Pools:     db.NewPools(closed, nil, nil, ""),
			Gate:      rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
			Audit:     clientipmaskingstoretest.Recorder(t),
			Positions: writepos.New(),
		},
		wake:              wk,
		entityExtNotifier: ext,
		registries:        regs.switchables(),
		secrets:           secrets,
		registry:          containerregistryservice.New(containerregistryservice.Options{}),
		storageProxies:    &vfolderservice.Registry{},
		export:            exporter,
	})
	if err != nil {
		t.Fatal(err)
	}
	h, err := newHandler(st, superadminAuth{}, serving{}, resolver.Options{})
	if err != nil {
		t.Fatal(err)
	}
	root, err := rootResolver(st, resolver.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return gen.NewExecutableSchema(gen.Config{Resolvers: root}).Schema(), h
}

type verdict int

const (
	accepted verdict = iota
	rejected
	// invalidSample is a request the input validation refused: the sample is wrong.
	invalidSample
	// unreached is a request that failed with checktx.Err before it built a search statement.
	unreached
	// unexpected is any other failure, a GraphQL document error, not-implemented and not-found
	// included: only the missing database is an expected failure.
	unexpected
)

// outcome is what one cell did.
type outcome struct {
	verdict verdict
	// reached is whether the request built a search statement.
	reached bool
	msg     string
	where   string
}

// collector records the outcome of every cell, by key, and the requests that went wrong. A cell
// is rejected when any request that carries it is rejected.
type collector struct {
	mu    sync.Mutex
	cells map[string]outcome
	// skipped are the cells of an operation of readsBeforeCheck that no request judged.
	skipped map[string]bool
	broken  map[string]string
}

func newCollector() *collector {
	return &collector{cells: map[string]outcome{}, skipped: map[string]bool{}, broken: map[string]string{}}
}

func (c *collector) add(key string, o outcome) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// An operation of readsBeforeCheck is skipped for a request that ended before its search
	// statement; an accepted or a rejected request is judged like any other.
	if !o.reached && (o.verdict == unreached || o.verdict == unexpected) && readsBeforeCheck()[o.where] != "" {
		c.skipped[key] = true
		return
	}
	switch o.verdict {
	case unreached, invalidSample, unexpected:
		c.broken[o.where+" "+o.msg[:min(len(o.msg), 120)]] = o.msg
		return
	case accepted, rejected:
	}
	if cur, ok := c.cells[key]; ok && cur.verdict == rejected {
		return
	}
	c.cells[key] = o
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

// checkOnlyCode is the error code of a read that ran no statement: the request passed every
// check up to the first statement.
func checkOnlyCode() string {
	_, body := problem.Of(checktx.Err())
	return body.ErrorCode
}

// classify turns the error code of a response into a verdict. An empty code is no error.
// reached tells whether the request built a search statement.
func classify(code string, reached bool) verdict {
	switch {
	case code == "" || code == checkOnlyCode():
		if !reached {
			return unreached
		}
		return accepted
	case strings.HasSuffix(code, "_bad-request") && strings.HasPrefix(code, "request_"):
		return invalidSample
	case strings.HasSuffix(code, "_bad-request"):
		return rejected
	}
	return unexpected
}

// graphqlOutcomes runs the cells of every filter and order argument of the fields of Query. The
// fields run in parallel.
func graphqlOutcomes(t *testing.T, schema *ast.Schema, h http.Handler, col *collector) {
	t.Helper()
	g := gqlTypes{schema: schema, memo: map[string]*inType{}}
	t.Run("graphql", func(t *testing.T) {
		for _, f := range schema.Query.Fields {
			if strings.HasPrefix(f.Name, "__") {
				continue
			}
			for _, arg := range f.Arguments {
				at := g.typ(arg.Type)
				elem, isList := at, at.kind == kindList
				if isList {
					elem = at.elem
				}
				if !isInputType(elem) {
					continue
				}
				cs := cells(elem, nil)
				others := map[string]any{}
				decls := []string{"$" + arg.Name + ": " + arg.Type.String()}
				args := []string{arg.Name + ": $" + arg.Name}
				for _, other := range f.Arguments {
					if other.Name == arg.Name || !other.Type.NonNull || other.DefaultValue != nil {
						continue
					}
					others[other.Name] = sample(g.typ(other.Type), 0)
					decls = append(decls, "$"+other.Name+": "+other.Type.String())
					args = append(args, other.Name+": $"+other.Name)
				}
				q := "query(" + strings.Join(decls, ", ") + ") { " + f.Name + "(" + strings.Join(args, ", ") + ")"
				if def := schema.Types[f.Type.Name()]; def != nil && (def.Kind == ast.Object || def.Kind == ast.Interface || def.Kind == ast.Union) {
					q += " { __typename" + errorSelection(def) + " }"
				}
				q += " }"
				groupBy, hasGroupBy := f.Arguments.ForName("groupBy"), strings.HasSuffix(elem.name, "AggregateOrderBy")
				hasGroupBy = hasGroupBy && groupBy != nil
				var groupType *inType
				if hasGroupBy {
					groupType = g.typ(groupBy.Type)
				}
				t.Run(f.Name+"."+arg.Name, func(t *testing.T) {
					t.Parallel()
					for _, c := range cs {
						query := q
						group := groupVars(groupType, c.path)
						if group != nil {
							query = strings.Replace(query, "query(", "query($groupBy: "+groupBy.Type.String()+", ", 1)
							query = strings.Replace(query, f.Name+"(", f.Name+"(groupBy: $groupBy, ", 1)
						}
						o := firstAccepted(c.vals, func(val map[string]any) outcome {
							var value any = val
							if isList {
								value = []any{val}
							}
							vars := map[string]any{arg.Name: value}
							maps.Copy(vars, others)
							if group != nil {
								vars["groupBy"] = group
							}
							return runGraphQL(t, h, query, vars)
						})
						o.where = "Query." + f.Name
						col.add(cellKey("gql", elem.name, c.path), o)
					}
				})
			}
		}
	})
}

// groupVars is the group by of an aggregate that groups by the field an order key of the cell
// names: an order by a group key is rejected for a field that is not in the group by. It is nil
// when the group by type has no such field.
func groupVars(groupBy *inType, path []string) map[string]any {
	if groupBy == nil || len(path) == 0 {
		return nil
	}
	f, ok := groupBy.field(path[0])
	if !ok {
		return nil
	}
	v := sample(f.typ, 1)
	if sf, ok := f.typ.field("string"); ok && f.typ.name == "ToManyGroup" {
		v = map[string]any{"string": sample(sf.typ, 1)}
	}
	if m, ok := v.(map[string]any); ok {
		delete(m, "includeEmpty")
		delete(m, "include_empty")
	}
	return map[string]any{path[0]: v}
}

// runGraphQL sends one request. An aggregate that needs a createdAt condition gets one.
func runGraphQL(t *testing.T, h http.Handler, q string, vars map[string]any) outcome {
	t.Helper()
	o := sendGraphQL(t, h, q, vars)
	if o.verdict == rejected && strings.Contains(o.msg, createdAtRule) {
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
	ctx, mark := checktx.With(context.Background())
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, adminGQLPath, bytes.NewReader(body))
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
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		return outcome{verdict: unexpected, msg: "body is not JSON: " + rec.Body.String()}
	}
	code, msg := itemCode(out.Data)
	if len(out.Errors) > 0 {
		e := out.Errors[0]
		code = e.Extensions.Code
		if code == "" {
			code = "graphql"
		}
		msg = code + ": " + e.Message
	}
	return outcomeOf(classify(code, mark.Reached()), msg, body, mark)
}

// restOutcomes runs the cells of the filter and order_by of every JSON POST body of the API.
func restOutcomes(t *testing.T, h http.Handler, col *collector) {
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
	t.Run("rest", func(t *testing.T) {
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
				cs := cells(ft, nil)
				t.Run(p+"."+f.name, func(t *testing.T) {
					t.Parallel()
					for _, c := range cs {
						o := firstAccepted(c.vals, func(val map[string]any) outcome {
							var value any = val
							if isList {
								value = []any{val}
							}
							doc := map[string]any{f.name: value}
							if gb, ok := body.field("group_by"); ok {
								if group := groupVars(gb.typ, c.path); group != nil && strings.HasSuffix(ft.name, "AggregateOrderBy") {
									doc["group_by"] = group
								}
							}
							for _, other := range body.fields {
								if other.required && other.name != f.name {
									doc[other.name] = sample(other.typ, 0)
								}
							}
							return runREST(t, h, p, doc)
						})
						o.where = "POST " + p
						col.add(cellKey("rest", ft.name, c.path), o)
					}
				})
			}
		}
	})
}

func runREST(t *testing.T, h http.Handler, path string, doc map[string]any) outcome {
	t.Helper()
	o := sendREST(t, h, path, doc)
	if o.verdict == rejected && strings.Contains(o.msg, createdAtRule) {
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
	ctx, mark := checktx.With(context.Background())
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var problem struct {
		Code string `json:"error_code"`
		Msg  string `json:"msg"`
	}
	if rec.Code >= http.StatusBadRequest {
		if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil {
			return outcome{verdict: unexpected, msg: "body is not JSON: " + rec.Body.String()}
		}
	}
	code, msg := problem.Code, problem.Code+": "+problem.Msg
	if rec.Code < http.StatusBadRequest {
		code, msg = itemCode(rec.Body.Bytes())
	}
	return outcomeOf(classify(code, mark.Reached()), msg, body, mark)
}

// errorSelection is the selection of the `error` field of a type that has one: a scoped aggregate
// answers the failure of a scope as the error of its item in a successful response.
func errorSelection(def *ast.Definition) string {
	if def != nil && def.Fields.ForName("error") != nil {
		return " error"
	}
	return ""
}

// itemCode finds the first `error` of an item of a successful response and returns the code and
// message to judge. The message of an internal error is masked, so it is the code of the
// check-only error (the request ran no statement); any other message is a rejection that the
// item carries as a bad request.
func itemCode(raw []byte) (string, string) {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return "", ""
	}
	msg := firstItemError(v, 0)
	switch msg {
	case "":
		return "", ""
	case internalErrorMessage:
		return checkOnlyCode(), msg
	}
	return "item_search_bad-request", "item_search_bad-request: " + msg
}

// internalErrorMessage is the message an item error carries for an error with no public message.
const internalErrorMessage = "Internal Server Error"

func firstItemError(v any, depth int) string {
	if depth > 4 {
		return ""
	}
	switch v := v.(type) {
	case map[string]any:
		if e, ok := v["error"].(string); ok && e != "" {
			return e
		}
		for _, k := range sortedKeys(v) {
			if e := firstItemError(v[k], depth+1); e != "" {
				return e
			}
		}
	case []any:
		for _, x := range v {
			if e := firstItemError(x, depth+1); e != "" {
				return e
			}
		}
	}
	return ""
}

// outcomeOf is the outcome of a request; a sample the validation refused and an unexpected
// failure carry the request.
func outcomeOf(v verdict, msg string, body []byte, mark *checktx.Mark) outcome {
	if v == unreached {
		msg = "failed before a search statement was built: " + msg
	}
	if v == invalidSample || v == unexpected || v == unreached {
		msg += "\nrequest " + string(body)
	}
	return outcome{verdict: v, msg: msg, reached: mark.Reached()}
}

// firstAccepted sends the values in turn and returns the outcome of the first one that is not
// rejected, or of the last one.
func firstAccepted(vals []map[string]any, send func(map[string]any) outcome) outcome {
	var o outcome
	for _, v := range vals {
		o = send(v)
		if o.verdict != rejected {
			return o
		}
	}
	return o
}

// covered reports whether a listed key is the key or a prefix of it at a path boundary.
func covered(listed, key string) bool {
	return key == listed || strings.HasPrefix(key, listed+".")
}

//nolint:paralleltest // noDBHandler replaces the default logger
func TestSchemaInputsAreAccepted(t *testing.T) {
	schema, h := noDBHandler(t)
	col := newCollector()
	graphqlOutcomes(t, schema, h, col)
	restOutcomes(t, h, col)
	for k, msg := range col.broken {
		t.Errorf("unexpected failure of %s: %s", k, msg)
	}
	var listed []string
	for _, list := range schemaInputExclusions() {
		listed = append(listed, list...)
	}
	for k := range schemaInputSampleGaps() {
		listed = append(listed, k)
	}
	keys := make([]string, 0, len(col.cells))
	for k := range col.cells {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	acceptedUnder := map[string][]string{}
	for _, k := range keys {
		o := col.cells[k]
		by := slices.IndexFunc(listed, func(l string) bool { return covered(l, k) })
		switch {
		case o.verdict == rejected && by < 0:
			t.Errorf("%s is rejected (%s: %s): fix the entity, or list the field in schemaInputExclusions", k, o.where, o.msg)
		case o.verdict == accepted && by >= 0:
			acceptedUnder[listed[by]] = append(acceptedUnder[listed[by]], k)
		}
	}
	for _, l := range listed {
		if cs := acceptedUnder[l]; len(cs) > 0 {
			t.Errorf("%s is listed in schemaInputExclusions but %d of its fields are accepted, such as %s: take it out, or list the fields that are rejected", l, len(cs), cs[0])
		}
		if !slices.ContainsFunc(keys, func(k string) bool { return covered(l, k) }) {
			t.Errorf("%s is in schemaInputExclusions but is no field of the schema: take it out", l)
		}
	}
}

// Every entity group of the list names the entity of the fields it holds.
func TestSchemaInputExclusionsAreGroupedByEntity(t *testing.T) {
	t.Parallel()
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
