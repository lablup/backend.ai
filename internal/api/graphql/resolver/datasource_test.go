package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/agentapi"
	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/datasourceplugin/datasourceplugintest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/datasource/datasourcestoretest"
)

// oneAgent answers every agent asked. A call of another operation panics.
type oneAgent struct{ agentapi.Ops }

func (oneAgent) BulkGet(_ context.Context, ids []entity.AgentID) (query.Partial[entity.AgentID, agent.Agent], error) {
	var out query.Partial[entity.AgentID, agent.Agent]
	for _, id := range ids {
		out.Successes = append(out.Successes, agent.Agent{ID: id})
	}
	return out, nil
}

func TestTheGraphQLDataSourceOperations(t *testing.T) {
	e := datasourcestoretest.New(t, migrationtest.New(t), datasourceplugintest.Kinds(t))
	r := &resolver.Resolver{}
	r.UseDataSources(e.Store)
	r.UseAgents(oneAgent{})
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: r}), validate.New(), nil)
	do := func(ctx context.Context, q string, variables map[string]any) string {
		t.Helper()
		body, err := json.Marshal(map[string]any{"query": q, "variables": variables})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if strings.Contains(rec.Body.String(), "pa55word") {
			t.Fatalf("the response holds the secret: %s", rec.Body)
		}
		return rec.Body.String()
	}
	ok := func(ctx context.Context, q string, variables map[string]any) map[string]any {
		t.Helper()
		var out struct {
			Data   map[string]any `json:"data"`
			Errors []any          `json:"errors"`
		}
		b := do(ctx, q, variables)
		if err := json.Unmarshal([]byte(b), &out); err != nil || len(out.Errors) > 0 {
			t.Fatalf("response = %s, %v", b, err)
		}
		return out.Data
	}
	const create = `mutation($in: CreateDataSourceInput!) { adminCreateDataSource(input: $in) { entityId hasSecret isDefault signal config } }`
	in := map[string]any{"in": map[string]any{
		"name": "a", "signal": "METRIC", "kind": "prometheus", "isDefault": true,
		"config": map[string]any{"query_url": "http://prometheus:9090"}, "secret": map[string]any{"password": "pa55word"},
	}}
	v := ok(e.Admin, create, in)["adminCreateDataSource"].(map[string]any)
	id, _ := v["entityId"].(string)
	if v["hasSecret"] != true || v["isDefault"] != true || v["signal"] != "METRIC" {
		t.Fatalf("created = %v", v)
	}
	if b := do(e.Admin, create, in); !strings.Contains(b, "data-source_create_conflict") {
		t.Errorf("a second data source of the name = %s", b)
	}

	const update = `mutation($id: UUID!, $in: UpdateDataSourceInput!) { updateDataSource(id: $id, input: $in) { name hasSecret isDefault } }`
	got := ok(e.Admin, update, map[string]any{"id": id, "in": map[string]any{"name": "b"}})["updateDataSource"].(map[string]any)
	if got["hasSecret"] != true {
		t.Errorf("an update with no secret = %v, want it kept", got)
	}
	got = ok(e.Admin, update, map[string]any{"id": id, "in": map[string]any{"secret": nil, "isDefault": false}})["updateDataSource"].(map[string]any)
	if got["hasSecret"] != false || got["isDefault"] != false {
		t.Errorf("a null secret = %v", got)
	}

	agentID := e.Agent(t)
	pair := map[string]any{"in": map[string]any{"dataSourceId": id, "agentId": agentID.UUID().String()}}
	ok(e.Admin, `mutation($in: DataSourceAgentPairInput!) { linkDataSourceAgent(input: $in) { signal } }`, pair)
	read := ok(e.Admin, `query($id: UUID!) { dataSource(id: $id) { name agents { totalCount items { agentId dataSource { name } } } } }`, map[string]any{"id": id})
	if b, _ := json.Marshal(read); !strings.Contains(string(b), agentID.UUID().String()) || !strings.Contains(string(b), `"totalCount":1`) {
		t.Errorf("data source = %s", b)
	}
	const ofAgent = `query($id: ID!) { node(id: $id) { ... on Agent { dataSources { signal dataSource { name } } } } }`
	node := map[string]any{"id": compat.EncodeID("Agent", agentID)}
	if b, _ := json.Marshal(ok(e.Admin, ofAgent, node)); !strings.Contains(string(b), `"name":"b"`) {
		t.Errorf("data sources of the agent = %s", b)
	}
	if b, _ := json.Marshal(ok(e.User, ofAgent, node)); !strings.Contains(string(b), `"dataSources":[]`) {
		t.Errorf("data sources of the agent for a user = %s, want none", b)
	}
	found := ok(e.Admin, `{ adminDataSources(filter: {signal: {equals: METRIC}}, orderBy: [{name: ASC}]) { totalCount } adminDataSourceAgents { totalCount } }`, nil)
	if b, _ := json.Marshal(found); strings.Count(string(b), `"totalCount":1`) != 2 {
		t.Errorf("search = %s", b)
	}

	missing := map[string]any{"dataSourceId": uuid.Must(uuid.NewV7()).String(), "agentId": agentID.UUID().String()}
	items := map[string]any{"in": map[string]any{"items": []any{missing, pair["in"]}}}
	for _, name := range []string{"partialBulkLinkDataSourceAgent", "partialBulkUnlinkDataSourceAgent"} {
		input := strings.ToUpper(name[:1]) + name[1:] + "Input"
		got := ok(e.Admin, `mutation($in: `+input+`!) { `+name+`(input: $in) { successes { agentId } failed { dataSourceId message } } }`, items)[name].(map[string]any)
		successes, _ := got["successes"].([]any)
		failed, _ := got["failed"].([]any)
		if len(successes) != 1 || len(failed) != 1 || failed[0].(map[string]any)["message"] == "" {
			t.Errorf("%s = %v, want one success and one failure with the reason", name, got)
		}
	}
	ok(e.Admin, `mutation($in: DataSourceAgentPairInput!) { linkDataSourceAgent(input: $in) { signal } }`, pair)

	for _, q := range []string{
		`{ adminDataSources { totalCount } }`,
		`mutation { purgeDataSource(id: "` + id + `") { name } }`,
		`mutation { unlinkDataSourceAgent(input: {dataSourceId: "` + id + `", agentId: "` + agentID.UUID().String() + `"}) { signal } }`,
	} {
		if b := do(e.User, q, nil); !strings.Contains(b, "forbidden") {
			t.Errorf("%s by a user = %s", q, b)
		}
	}
}
