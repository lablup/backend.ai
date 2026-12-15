package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/history"
)

const nodeFields = `node { id targetType targetId category fromState toState actor { __typename type ... on TransitionHistoryUserActor { userId } } phase result errorCode message attempts createdAt updatedAt } cursor`

type response struct {
	Data   map[string]json.RawMessage `json:"data"`
	Errors []struct {
		Message    string         `json:"message"`
		Extensions map[string]any `json:"extensions"`
	} `json:"errors"`
}

func post(t *testing.T, ops *historyapitest.Fake, query string, variables map[string]any) response {
	t.Helper()
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: &resolver.Resolver{History: ops}}), validate.New(), nil)
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out response
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	return out
}

func TestGlobalConnectionConvertsTheArgumentsAndThePage(t *testing.T) {
	ops := &historyapitest.Fake{Page: history.CursorPage{Items: historyapitest.Items(2), HasNext: true}}
	res := post(t, ops, `query($filter: AdminTransitionHistoryFilter, $first: Int, $after: String) {
		adminTransitionHistoryConnection(filter: $filter, first: $first, after: $after) {
			edges { `+nodeFields+` } pageInfo { hasNextPage hasPreviousPage startCursor endCursor } } }`,
		map[string]any{
			"first": 2, "after": "c0",
			"filter": map[string]any{
				"category":   map[string]any{"in": []string{"DESIRED_STATE"}, "notEquals": "STATE"},
				"result":     map[string]any{"equals": "FAILURE"},
				"targetId":   map[string]any{"equals": "0192f4a0-0000-7000-8000-00000000aaaa"},
				"toState":    map[string]any{"startsWith": "del"},
				"createdAt":  map[string]any{"after": "2026-12-01T00:00:00Z"},
				"OR":         []any{map[string]any{"fromState": map[string]any{"equals": "ready"}}},
				"NOT":        []any{map[string]any{"AND": []any{map[string]any{"result": map[string]any{"equals": "SUCCESS"}}}}},
				"actorType":  map[string]any{"equals": "WORKER"},
				"actorId":    map[string]any{"notIn": []string{"0192f4a0-0000-7000-8000-00000000bbbb"}},
				"targetType": map[string]any{"equals": "domain"},
			},
		})
	if len(res.Errors) > 0 {
		t.Fatalf("errors = %+v", res.Errors)
	}

	in := ops.Global
	if in == nil || in.After == nil || *in.After != "c0" || *in.Limit != 2 {
		t.Fatalf("input = %+v", in)
	}
	f := in.Filter
	if f.Category == nil || len(f.Category.In) != 1 || f.Category.In[0] != history.CategoryDesiredState || *f.Category.NotEquals != history.CategoryState {
		t.Errorf("category = %+v", f.Category)
	}
	if f.Result == nil || *f.Result.Equals != history.ResultFailure || f.TargetType == nil || *f.TargetType.Equals != "domain" {
		t.Errorf("result, target type = %+v %+v", f.Result, f.TargetType)
	}
	if f.TargetID == nil || f.TargetID.Equals == nil || f.ActorID == nil || len(f.ActorID.NotIn) != 1 || f.ActorType == nil || *f.ActorType.Equals != history.ActorWorker || *f.ToState.StartsWith != "del" || f.CreatedAt.After == nil {
		t.Errorf("filters = %+v", f)
	}
	if len(f.Or) != 1 || len(f.Not) != 1 || *f.Not[0].And[0].Result.Equals != history.ResultSuccess {
		t.Errorf("nested = %+v %+v", f.Or, f.Not)
	}

	var conn struct {
		Edges []struct {
			Node   map[string]any `json:"node"`
			Cursor string         `json:"cursor"`
		} `json:"edges"`
		PageInfo map[string]any `json:"pageInfo"`
	}
	if err := json.Unmarshal(res.Data["adminTransitionHistoryConnection"], &conn); err != nil {
		t.Fatal(err)
	}
	if len(conn.Edges) != 2 || conn.Edges[0].Cursor != "c1" {
		t.Fatalf("edges = %+v", conn.Edges)
	}
	n := conn.Edges[0].Node
	if n["id"] != "0192f4a0-0000-7000-8000-000000000001" || n["category"] != "STATE" || n["result"] != "SUCCESS" ||
		!reflect.DeepEqual(n["actor"], map[string]any{"__typename": "TransitionHistoryUserActor", "type": "USER", "userId": "0192f4a0-0000-7000-8000-00000000bbbb"}) || n["fromState"] != "ready" || n["toState"] != "deleted" || n["errorCode"] != nil || n["attempts"] != float64(1) {
		t.Errorf("node = %v", n)
	}
	p := conn.PageInfo
	if p["hasNextPage"] != true || p["hasPreviousPage"] != false || p["startCursor"] != "c1" || p["endCursor"] != "c2" {
		t.Errorf("pageInfo = %v", p)
	}
}

func TestEachKindOfActorIsItsConcreteType(t *testing.T) {
	items := historyapitest.Items(2)
	items[1].Record.ActorType, items[1].Record.ActorID = history.ActorWorker, nil
	ops := &historyapitest.Fake{Page: history.CursorPage{Items: items}}
	res := post(t, ops, `{ adminTransitionHistoryConnection { edges { node { actor {
		type
		... on TransitionHistoryUserActor { userId }
		... on TransitionHistoryWorkerActor { __typename }
	} } } } }`, nil)
	if len(res.Errors) > 0 {
		t.Fatalf("errors = %+v", res.Errors)
	}
	want := `{"edges":[{"node":{"actor":{"type":"USER","userId":"0192f4a0-0000-7000-8000-00000000bbbb"}}},{"node":{"actor":{"type":"WORKER","__typename":"TransitionHistoryWorkerActor"}}}]}`
	if got := string(res.Data["adminTransitionHistoryConnection"]); got != want {
		t.Errorf("data = %s, want %s", got, want)
	}
}

func TestAnEmptyActorTypeFilterIsRejected(t *testing.T) {
	ops := &historyapitest.Fake{}
	res := post(t, ops, `query($f: AdminTransitionHistoryFilter) { adminTransitionHistoryConnection(filter: $f) { edges { cursor } } }`,
		map[string]any{"f": map[string]any{"actorType": map[string]any{"in": []string{}}}})
	if len(res.Errors) == 0 || res.Errors[0].Extensions["code"] != "request_validate_bad-request" {
		t.Errorf("errors = %+v", res.Errors)
	}
	if ops.Global != nil {
		t.Error("the operation ran for a bad request")
	}
}

func TestAnEmptyConnectionHasNoCursors(t *testing.T) {
	res := post(t, &historyapitest.Fake{}, `{ adminTransitionHistoryConnection { edges { cursor } pageInfo { hasNextPage startCursor endCursor } } }`, nil)
	if len(res.Errors) > 0 {
		t.Fatalf("errors = %+v", res.Errors)
	}
	if got, want := string(res.Data["adminTransitionHistoryConnection"]), `{"edges":[],"pageInfo":{"hasNextPage":false,"startCursor":null,"endCursor":null}}`; got != want {
		t.Errorf("data = %s, want %s", got, want)
	}
}

func TestAStringListOperatorReachesTheFilter(t *testing.T) {
	ops := &historyapitest.Fake{}
	res := post(t, ops, `query($f: AdminTransitionHistoryFilter) { adminTransitionHistoryConnection(filter: $f) { edges { cursor } } }`,
		map[string]any{"f": map[string]any{"toState": map[string]any{"in": []string{"a", "b"}}}})
	if len(res.Errors) > 0 {
		t.Fatalf("errors = %+v", res.Errors)
	}
	f := ops.Global.Filter
	if f.ToState == nil || !slices.Equal(f.ToState.In, []string{"a", "b"}) {
		t.Errorf("filter = %+v", f)
	}
}

func TestScopedConnectionConvertsTheTarget(t *testing.T) {
	ops := &historyapitest.Fake{Page: history.CursorPage{Items: historyapitest.Items(1)}}
	id := "0192f4a0-0000-7000-8000-00000000aaaa"
	res := post(t, ops, `query($target: TransitionHistoryTargetInput!, $filter: ScopedTransitionHistoryFilter) {
		scopedTransitionHistoryConnection(target: $target, filter: $filter, first: 5) { edges { cursor } } }`,
		map[string]any{
			"target": map[string]any{"type": "domain", "id": id},
			"filter": map[string]any{"category": map[string]any{"equals": "DESIRED_STATE"}},
		})
	if len(res.Errors) > 0 {
		t.Fatalf("errors = %+v", res.Errors)
	}
	in := ops.Scoped
	if in == nil || len(ops.Targets) != 1 || ops.Targets[0].Type != entity.Type("domain") || ops.Targets[0].ID != uuid.MustParse(id) || *in.Limit != 5 || in.After != nil {
		t.Fatalf("input = %+v", in)
	}
	if in.Filter.Category == nil || *in.Filter.Category.Equals != history.CategoryDesiredState {
		t.Errorf("filter = %+v", in.Filter)
	}
}

func TestArgumentRulesAreCheckedBeforeTheResolver(t *testing.T) {
	id := "0192f4a0-0000-7000-8000-00000000aaaa"
	cases := []struct {
		name, query string
		variables   map[string]any
		code        string
	}{
		{"an empty target type", `query($t: TransitionHistoryTargetInput!) { scopedTransitionHistoryConnection(target: $t) { edges { cursor } } }`,
			map[string]any{"t": map[string]any{"type": "", "id": id}}, "request_validate_bad-request"},
		{"a target type over 64 characters", `query($t: TransitionHistoryTargetInput!) { scopedTransitionHistoryConnection(target: $t) { edges { cursor } } }`,
			map[string]any{"t": map[string]any{"type": strings.Repeat("x", 65), "id": id}}, "request_validate_bad-request"},
		{"an empty category list", `query($f: AdminTransitionHistoryFilter) { adminTransitionHistoryConnection(filter: $f) { edges { cursor } } }`,
			map[string]any{"f": map[string]any{"category": map[string]any{"in": []string{}}}}, "request_validate_bad-request"},
		{"an empty AND", `query($f: AdminTransitionHistoryFilter) { adminTransitionHistoryConnection(filter: $f) { edges { cursor } } }`,
			map[string]any{"f": map[string]any{"AND": []any{}}}, "request_validate_bad-request"},
		{"an unknown category", `query($f: AdminTransitionHistoryFilter) { adminTransitionHistoryConnection(filter: $f) { edges { cursor } } }`,
			map[string]any{"f": map[string]any{"category": map[string]any{"equals": "BOGUS"}}}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ops := &historyapitest.Fake{}
			res := post(t, ops, c.query, c.variables)
			if len(res.Errors) == 0 {
				t.Fatal("no error")
			}
			if code := res.Errors[0].Extensions["code"]; c.code != "" && code != c.code {
				t.Errorf("code = %v, want %s", code, c.code)
			}
			if ops.Global != nil || ops.Scoped != nil {
				t.Error("the operation ran for a bad request")
			}
		})
	}
}

func TestAnErrorOfTheOperationIsTheErrorCode(t *testing.T) {
	err := errcode.NewEntity(entity.TransitionHistoryKind{}.FieldType(), errcode.Search, errcode.Forbidden).WithMsg("no global read")
	res := post(t, &historyapitest.Fake{Err: err}, `{ adminTransitionHistoryConnection { edges { cursor } } }`, nil)
	if len(res.Errors) != 1 || res.Errors[0].Extensions["code"] != "transition-history_search_forbidden" {
		t.Errorf("errors = %+v", res.Errors)
	}
	if string(res.Data["adminTransitionHistoryConnection"]) != "" && string(res.Data["adminTransitionHistoryConnection"]) != "null" {
		t.Errorf("data = %s", res.Data["adminTransitionHistoryConnection"])
	}
}

// The length limit of the target type in the schema, which code generation puts in the
// validate tag, is the size of the column that holds it.
func TestTargetTypeLimitEqualsTheGoConstant(t *testing.T) {
	f, ok := reflect.TypeFor[gen.TransitionHistoryTargetInput]().FieldByName("Type")
	if !ok {
		t.Fatal("no Type field")
	}
	want := "min=1,max=" + strconv.Itoa(history.MaxTargetTypeLength)
	if got := f.Tag.Get("validate"); got != want {
		t.Fatalf("validate tag = %q, want %q (history.MaxTargetTypeLength)", got, want)
	}
}
