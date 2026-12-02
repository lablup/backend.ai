package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const compatBaseGQL = `schema {
  query: Query
}

interface Node {
  id: ID!
}

enum Status {
  READY
  DONE
}

union Result = Alpha | Beta

type Alpha implements Node {
  id: ID!
  name: String
  status: Status!
  tags: [String!]!
}

type Beta {
  id: ID!
}

input Filter {
  name: String
  limit: Int!
}

type Query {
  alpha(id: ID!, filter: Filter, first: Int): Alpha
  results: [Result!]
}
`

func gqlChanges(t *testing.T, newSrc string) []string {
	t.Helper()
	oldDoc, err := parseGQL("old", []byte(compatBaseGQL))
	if err != nil {
		t.Fatal(err)
	}
	newDoc, err := parseGQL("new", []byte(newSrc))
	if err != nil {
		t.Fatal(err)
	}
	return gqlBreaking(oldDoc, newDoc)
}

func edit(t *testing.T, old, repl string) string {
	t.Helper()
	if !strings.Contains(compatBaseGQL, old) {
		t.Fatalf("base has no %q", old)
	}
	return strings.Replace(compatBaseGQL, old, repl, 1)
}

func TestCompatGQLBreakingKinds(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"type removed", edit(t, "type Beta {\n  id: ID!\n}\n", "type Beta2 {\n  id: ID!\n}\n") + "", "graphql type removed: Beta"},
		{"field removed", edit(t, "  name: String\n  status", "  status"), "graphql field removed: Alpha.name"},
		{"field renamed", edit(t, "  name: String\n  status", "  title: String\n  status"), "graphql field removed: Alpha.name"},
		{"argument removed", edit(t, "first: Int", ""), "graphql argument removed: Query.alpha(first)"},
		{"enum value removed", edit(t, "  DONE\n", ""), "graphql enum value removed: Status.DONE"},
		{"union member removed", edit(t, "Alpha | Beta", "Alpha"), "graphql union member removed: Result = Beta"},
		{"interface removed", edit(t, "type Alpha implements Node", "type Alpha"), "graphql interface removed: Alpha implements Node"},
		{"kind changed", edit(t, "type Beta {", "interface Beta {"), "graphql type kind changed: Beta (OBJECT -> INTERFACE)"},
		{"output nullable", edit(t, "status: Status!", "status: Status"), "graphql field type changed: Alpha.status (Status! -> Status)"},
		{"output type", edit(t, "name: String\n", "name: Int\n"), "graphql field type changed: Alpha.name (String -> Int)"},
		{"output list", edit(t, "tags: [String!]!", "tags: String!"), "graphql field type changed: Alpha.tags ([String!]! -> String!)"},
		{"input field type", edit(t, "name: String\n  limit", "name: Int\n  limit"), "graphql input field type changed: Filter.name (String -> Int)"},
		{"input field non-null", edit(t, "name: String\n  limit", "name: String!\n  limit"), "graphql input field type changed: Filter.name (String -> String!)"},
		{"argument non-null", edit(t, "first: Int", "first: Int!"), "graphql argument type changed: Query.alpha(first) (Int -> Int!)"},
		{"input required added", edit(t, "  limit: Int!\n", "  limit: Int!\n  offset: Int!\n"), "graphql input field required added: Filter.offset"},
		{"argument required added", edit(t, "first: Int", "first: Int, after: String!"), "graphql argument required added: Query.alpha(after)"},
		{"root field removed", edit(t, "  results: [Result!]\n", ""), "graphql field removed: Query.results"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := gqlChanges(t, c.src)
			if !reflect.DeepEqual(got, []string{c.want}) {
				t.Errorf("changes = %q, want [%q]", got, c.want)
			}
		})
	}
}

func TestCompatGQLNonBreaking(t *testing.T) {
	src := edit(t, "type Query {", `type Gamma {
  id: ID!
}

type Query {
  gamma: Gamma`)
	src = strings.Replace(src, "  DONE\n", "  DONE\n  FAILED\n", 1)
	src = strings.Replace(src, "status: Status!", "status: Status!\n  extra: String", 1)
	src = strings.Replace(src, "name: String\n", "name: String!\n", 1)
	src = strings.Replace(src, "limit: Int!", "limit: Int\n  offset: Int", 1)
	src = strings.Replace(src, "first: Int", "first: Int, after: String, last: Int! = 10", 1)
	src = strings.Replace(src, "union Result = Alpha | Beta", "union Result = Alpha | Beta | Gamma", 1)
	if got := gqlChanges(t, src); len(got) != 0 {
		t.Errorf("non-breaking additions reported: %q", got)
	}
}

func TestCompatGQLInputDefaultMakesNonNullCompatible(t *testing.T) {
	src := edit(t, "first: Int", "first: Int! = 5")
	if got := gqlChanges(t, src); len(got) != 0 {
		t.Errorf("a default value: %q", got)
	}
}

func TestCompatGQLExtensionsAreFolded(t *testing.T) {
	src := edit(t, "type Query {\n  alpha(id: ID!, filter: Filter, first: Int): Alpha\n  results: [Result!]\n}\n",
		"type Query {\n  results: [Result!]\n}\n\nextend type Query {\n  alpha(id: ID!, filter: Filter, first: Int): Alpha\n}\n")
	if got := gqlChanges(t, src); len(got) != 0 {
		t.Errorf("a root field moved to an extension: %q", got)
	}
}

const compatBaseREST = `{
  "openapi": "3.1.0",
  "paths": {
    "/v2/items/search": {
      "post": {
        "parameters": [{"name": "limit", "in": "query", "schema": {"type": "integer"}}],
        "requestBody": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/SearchInput"}}}},
        "responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/ItemList"}}}}, "404": {}}
      }
    },
    "/v2/items/{id}": {
      "get": {"responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Item"}}}}}},
      "delete": {"responses": {"204": {}}}
    }
  },
  "components": {
    "schemas": {
      "SearchInput": {"type": "object", "required": ["query"], "properties": {"query": {"type": "string"}, "kind": {"type": "string", "enum": ["a", "b"]}}},
      "ItemList": {"type": "object", "required": ["items"], "properties": {"items": {"type": "array", "items": {"$ref": "#/components/schemas/Item"}}}},
      "Item": {"type": "object", "required": ["id"], "properties": {"id": {"type": "string"}, "size": {"type": "integer"}}}
    }
  }
}`

func restChanges(t *testing.T, edits ...string) []string {
	t.Helper()
	src := compatBaseREST
	for i := 0; i < len(edits); i += 2 {
		if !strings.Contains(src, edits[i]) {
			t.Fatalf("base has no %q", edits[i])
		}
		src = strings.Replace(src, edits[i], edits[i+1], 1)
	}
	load := func(s string) object {
		dir := t.TempDir()
		p := filepath.Join(dir, "doc.json")
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		doc, err := readSnapshot(p)
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	return restBreaking(load(compatBaseREST), load(src))
}

func TestCompatRESTBreakingKinds(t *testing.T) {
	cases := []struct {
		name  string
		edits []string
		want  []string
	}{
		{"path removed", []string{`"/v2/items/{id}"`, `"/v2/items/other/{id}"`}, []string{"openapi path removed: /v2/items/{id}"}},
		{"operation removed", []string{`"delete": {"responses": {"204": {}}}`, `"put": {"responses": {"204": {}}}`}, []string{"openapi operation removed: DELETE /v2/items/{id}"}},
		{"parameter removed", []string{`"parameters": [{"name": "limit", "in": "query", "schema": {"type": "integer"}}],`, ``}, []string{"openapi parameter removed: POST /v2/items/search (query limit)"}},
		{"parameter required added", []string{`"in": "query", "schema"`, `"in": "query", "required": true, "schema"`}, []string{"openapi parameter required added: POST /v2/items/search (query limit)"}},
		{"parameter type", []string{`"schema": {"type": "integer"}}]`, `"schema": {"type": "string"}}]`}, []string{"openapi type changed: POST /v2/items/search parameter query limit (integer -> string)"}},
		{"response removed", []string{`, "404": {}`, ``}, []string{"openapi response removed: POST /v2/items/search 404"}},
		{"request body removed", []string{`"requestBody": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/SearchInput"}}}},`, ``}, []string{"openapi request body removed: POST /v2/items/search"}},
		{"response property removed", []string{`"size": {"type": "integer"}`, `"weight": {"type": "integer"}`}, []string{"openapi property removed: schema Item (response).size"}},
		{"response property type", []string{`"size": {"type": "integer"}`, `"size": {"type": "string"}`}, []string{"openapi type changed: schema Item (response).size (integer -> string)"}},
		{"response required removed", []string{`"required": ["id"]`, `"required": []`}, []string{"openapi property required removed: schema Item (response).id"}},
		{"request required added", []string{`"required": ["query"]`, `"required": ["query", "kind"]`}, []string{"openapi property required added: schema SearchInput (request).kind"}},
		{"request type", []string{`"query": {"type": "string"}`, `"query": {"type": "integer"}`}, []string{"openapi type changed: schema SearchInput (request).query (string -> integer)"}},
		{"enum value removed", []string{`"enum": ["a", "b"]`, `"enum": ["a"]`}, []string{"openapi enum value removed: schema SearchInput (request).kind (b)"}},
		{"nested array item", []string{`"id": {"type": "string"}`, `"id": {"type": "integer"}`}, []string{"openapi type changed: schema Item (response).id (string -> integer)"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := restChanges(t, c.edits...)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("changes = %q, want %q", got, c.want)
			}
		})
	}
}

func TestCompatRESTNonBreaking(t *testing.T) {
	got := restChanges(t,
		`"size": {"type": "integer"}`, `"size": {"type": "integer"}, "color": {"type": "string"}`,
		`"enum": ["a", "b"]`, `"enum": ["a", "b", "c"]`,
		`"required": ["id"]`, `"required": ["id", "color"]`,
		`"204": {}}`, `"204": {}, "409": {}}`,
	)
	if len(got) != 0 {
		t.Errorf("non-breaking additions reported: %q", got)
	}
}

func TestApplyAllowlist(t *testing.T) {
	changes := []string{"graphql type removed: A", "graphql field removed: B.c"}
	entries := []allowEntry{{Change: "graphql type removed: A", WebUI: "BAI-1"}, {Change: "graphql field removed: B.c", WebUI: "BAI-2"}}
	if got := applyAllowlist(changes, entries); len(got) != 0 {
		t.Errorf("all allowed: %q", got)
	}
	got := applyAllowlist(changes, entries[:1])
	if len(got) != 1 || !strings.Contains(got[0], "not in "+compatAllowlist) || !strings.Contains(got[0], "B.c") {
		t.Errorf("one change outside the list: %q", got)
	}
	got = applyAllowlist(changes[:1], entries)
	if len(got) != 1 || !strings.Contains(got[0], "matches no breaking change") || !strings.Contains(got[0], "B.c") {
		t.Errorf("one unmatched entry: %q", got)
	}
}

func writeAllowlist(t *testing.T, root, body string) {
	t.Helper()
	p := filepath.Join(root, compatAllowlist)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadAllowlist(t *testing.T) {
	root := t.TempDir()
	if got, err := readAllowlist(filepath.Join(root, compatAllowlist)); err != nil || got != nil {
		t.Fatalf("a missing file: %v, %v", got, err)
	}
	cases := map[string]string{
		"no webui":      "entries:\n  - change: graphql type removed: A\n",
		"no change":     "entries:\n  - webui: BAI-1\n",
		"duplicate":     "entries:\n  - {change: 'graphql type removed: A', webui: BAI-1}\n  - {change: 'graphql type removed: A', webui: BAI-2}\n",
		"unknown field": "entries:\n  - {change: 'graphql type removed: A', webui: BAI-1, note: x}\n",
	}
	for name, body := range cases {
		writeAllowlist(t, root, body)
		if _, err := readAllowlist(filepath.Join(root, compatAllowlist)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	writeAllowlist(t, root, "entries: []\n")
	if got, err := readAllowlist(filepath.Join(root, compatAllowlist)); err != nil || len(got) != 0 {
		t.Errorf("an empty list: %v, %v", got, err)
	}
}

func TestCompatZeroRightAfterSplit(t *testing.T) {
	root := setup(t)
	if err := run([]string{"compat", "--root", root}); err != nil {
		t.Fatalf("no new schema: %v", err)
	}
}

func TestCompatAllowlistEndToEnd(t *testing.T) {
	root := setup(t)
	if err := os.Remove(filepath.Join(root, restDir, "projects.yaml")); err != nil {
		t.Fatal(err)
	}
	const change = "openapi path removed: /v2/projects/search"

	err := run([]string{"compat", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "breaking change not in "+compatAllowlist+": "+change) {
		t.Fatalf("a breaking change outside the allowlist: %v", err)
	}

	writeAllowlist(t, root, "entries:\n  - change: '"+change+"'\n    webui: BAI-1\n")
	if err := run([]string{"compat", "--root", root}); err != nil {
		t.Fatalf("an allowlisted change: %v", err)
	}

	writeAllowlist(t, root, "entries:\n  - {change: '"+change+"', webui: BAI-1}\n  - {change: 'graphql type removed: Nothing', webui: BAI-2}\n")
	err = run([]string{"compat", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "matches no breaking change (remove it): graphql type removed: Nothing") {
		t.Fatalf("an unmatched entry: %v", err)
	}
}

func TestCompatGQLEndToEnd(t *testing.T) {
	root := setup(t)
	replaceInFile(t, filepath.Join(root, gqlDir, "model_deployment.graphqls"), "owner: UserV2\n", "")
	err := run([]string{"compat", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "graphql field removed: ModelDeployment.owner") {
		t.Fatalf("a removed field: %v", err)
	}
	writeNewGQL(t, root, "extra.graphqls", "type Extra {\n  id: ID!\n}\n")
	replaceInFile(t, filepath.Join(root, gqlDir, "model_deployment.graphqls"), "status: DeploymentStatus!", "status: DeploymentStatus!\n  note: String")
	writeAllowlist(t, root, "entries:\n  - {change: 'graphql field removed: ModelDeployment.owner', webui: BAI-1}\n")
	if err := run([]string{"compat", "--root", root}); err != nil {
		t.Fatalf("an added type and field with the removal allowed: %v", err)
	}
}

func TestRelaySchema(t *testing.T) {
	root := setup(t)
	graphene := "type Query {\n  legacy: String\n}\n\ntype AgentNode implements Node {\n  id: ID!\n  name: String\n}\n\ninterface Node {\n  id: ID!\n}\n"
	p := filepath.Join(root, gqlGrapheneSchema)
	if err := os.WriteFile(p, []byte(graphene), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "relay.graphql")
	if err := run([]string{"relay-schema", "--root", root, "--out", out}); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, out)
	for _, want := range []string{"legacy: String", "type UserV2 implements Node", "type ModelDeployment", "deployment(id: ID!)", "type AgentNode implements Node"} {
		if !strings.Contains(got, want) {
			t.Errorf("relay schema has no %q", want)
		}
	}
	for _, bad := range []string{"@key", "_Service", "@link"} {
		if strings.Contains(got, bad) {
			t.Errorf("relay schema keeps %q", bad)
		}
	}
	if strings.Count(got, "interface Node") != 1 {
		t.Errorf("Node defined more than once")
	}
}

func TestRelaySchemaPrecedence(t *testing.T) {
	root := setup(t)
	graphene := `interface Node {
  id: ID!
}

type Domain implements Node {
  id: ID!
  legacyOnly: String
}

type UserV2 {
  graphene: String
}

type AgentNode implements Node {
  id: ID!
}

type Query {
  domain(name: String): Domain
  user: String
  legacy: String
}
`
	if err := os.WriteFile(filepath.Join(root, gqlGrapheneSchema), []byte(graphene), 0o644); err != nil {
		t.Fatal(err)
	}
	writeNewGQL(t, root, "domain.graphqls", "type Domain implements Node {\n  id: ID!\n  name: String!\n}\n\ntype Query {\n  domain(id: ID!): Domain\n}\n")
	doc, err := composeRelay(root)
	if err != nil {
		t.Fatal(err)
	}
	got := formatGQL(doc)
	section := func(header string) string {
		i := strings.Index(got, header)
		if i < 0 {
			t.Fatalf("no %q in the relay schema", header)
		}
		rest := got[i:]
		return rest[:strings.Index(rest, "\n}\n")]
	}
	domain := section("type Domain")
	if !strings.Contains(domain, "name: String!") || strings.Contains(domain, "legacyOnly") {
		t.Errorf("the new Domain replaces the graphene one whole:\n%s", domain)
	}
	user := section("type UserV2")
	if !strings.Contains(user, "name: String!") || strings.Contains(user, "graphene") {
		t.Errorf("the legacy v2 type replaces the graphene one whole:\n%s", user)
	}
	query := section("type Query")
	if !strings.Contains(query, "domain(id: ID!): Domain") || strings.Contains(query, "domain(name") {
		t.Errorf("the new root field domain wins:\n%s", query)
	}
	if strings.Contains(query, "  user: String") || !strings.Contains(query, "user(id: ID!): UserV2") {
		t.Errorf("the legacy v2 root field user wins over graphene:\n%s", query)
	}
	if !strings.Contains(query, "legacy: String") || !strings.Contains(query, "deployment(id: ID!)") {
		t.Errorf("distinct root fields are kept:\n%s", query)
	}
	if strings.Count(got, "type Query") != 1 {
		t.Errorf("Query is defined once")
	}
}
