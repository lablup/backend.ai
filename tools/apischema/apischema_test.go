package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const testGQL = `directive @key(fields: String!) on OBJECT

schema @link(url: "https://example.com") {
  query: Query
  mutation: Mutation
}

scalar UUID

interface Node {
  id: ID!
}

"""A user."""
type UserV2 implements Node {
  id: ID!
  name: String!
}

input UserV2Filter {
  name: String
}

type UserV2Connection {
  edges: [UserV2]!
  pageInfo: PageInfo!
}

input CreateUsersV2Input {
  name: String!
}

type CreateUsersV2Payload {
  user: UserV2!
}

type ModelDeployment implements Node {
  id: ID!
  status: DeploymentStatus!
  detail: DeploymentDetail
  page: PageInfo
  owner: UserV2
}

enum DeploymentStatus {
  READY
}

"""Only the deployment refers to this."""
type DeploymentDetail {
  note: String
}

type PageInfo {
  hasNext: Boolean!
}

extend type AgentNode implements Node @key(fields: "id") {
  id: ID!
}

type Agent implements Node {
  id: ID!
}

type _Service {
  sdl: String!
}

type Query {
  _service: _Service!
  user(id: ID!): UserV2
  users(filter: UserV2Filter): UserV2Connection
  deployment(id: ID!): ModelDeployment
  ping: String!
}

type Mutation {
  noop: Boolean
  createUsers(input: CreateUsersV2Input!): CreateUsersV2Payload
}
`

const testREST = `{
  "openapi": "3.1.0",
  "info": {"title": "T", "version": "1"},
  "paths": {
    "/v2/users/search": {"post": {"tags": ["v2/users"], "requestBody": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/SearchInput"}}}},
      "responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/UserList"}}}}}}},
    "/v2/projects/search": {"post": {"tags": ["v2/projects"], "responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/ProjectList"}}}}}}},
    "/v2/deployments/revision-presets/{id}": {"get": {"tags": ["v2/deployments/revision-presets"], "parameters": [{"name": "id", "in": "path"}]}},
    "/folders": {"get": {"tags": ["legacy"], "responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Legacy"}}}}}}}
  },
  "components": {
    "securitySchemes": {"TokenAuth": {"type": "http", "scheme": "bearer"}},
    "schemas": {
      "SearchInput": {"type": "object", "properties": {"limit": {"type": "integer", "maximum": 9223372036854775807, "default": 10}, "ratio": {"type": "number", "default": 0.5}}},
      "UserList": {"type": "object", "properties": {"items": {"type": "array", "items": {"$ref": "#/components/schemas/Page"}}}},
      "ProjectList": {"type": "object", "properties": {"page": {"$ref": "#/components/schemas/Page"}}},
      "Page": {"type": "object", "properties": {"total": {"type": "integer"}}},
      "Legacy": {"type": "string"}
    }
  }
}
`

func setup(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for rel, content := range map[string]string{gqlSnapshot: testGQL, restSnapshot: testREST} {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := run([]string{"split", "--root", root}); err != nil {
		t.Fatal(err)
	}
	return root
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func replaceInFile(t *testing.T, path, old, repl string) {
	t.Helper()
	s := readFile(t, path)
	if !strings.Contains(s, old) {
		t.Fatalf("%s has no %q", path, old)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(s, old, repl, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWords(t *testing.T) {
	tests := map[string][]string{
		"ImageV2Alias":  {"Image", "V2", "Alias"},
		"VFSStorage":    {"VFS", "Storage"},
		"UUIDFilter":    {"UUID", "Filter"},
		"adminCreateX":  {"admin", "Create", "X"},
		"Agent":         {"Agent"},
		"KeyPairV2Edge": {"Key", "Pair", "V2", "Edge"},
	}
	for in, want := range tests {
		if got := words(in); !reflect.DeepEqual(got, want) {
			t.Errorf("words(%q) = %v, want %v", in, got, want)
		}
	}
	if got := snake("VFolderAutoMount"); got != "v_folder_auto_mount" {
		t.Errorf("snake = %q", got)
	}
}

func TestSplitAssignsByEntity(t *testing.T) {
	root := setup(t)
	dir := filepath.Join(root, gqlDir)
	user := readFile(t, filepath.Join(dir, "user_v2.graphqls"))
	for _, want := range []string{
		"type UserV2 implements Node", "input UserV2Filter", "type UserV2Connection",
		"input CreateUsersV2Input", "type CreateUsersV2Payload", // plural, verb in front
		"extend type Query", "user(id: ID!)", "users(filter", "extend type Mutation", "createUsers(",
	} {
		if !strings.Contains(user, want) {
			t.Errorf("user_v2.graphqls lacks %q", want)
		}
	}
	deployment := readFile(t, filepath.Join(dir, "model_deployment.graphqls"))
	if !strings.Contains(deployment, "type ModelDeployment") || !strings.Contains(deployment, "deployment(id: ID!)") {
		t.Errorf("model_deployment.graphqls lacks the entity or its root field:\n%s", deployment)
	}
	// Only the deployment refers to these: assigned by reference.
	for _, want := range []string{"enum DeploymentStatus", "type DeploymentDetail"} {
		if !strings.Contains(deployment, want) {
			t.Errorf("model_deployment.graphqls lacks %q", want)
		}
	}
	common := readFile(t, filepath.Join(dir, "common.graphqls"))
	for _, want := range []string{"directive @key", "schema @link", "scalar UUID", "interface Node", "type PageInfo", "type _Service", "_service: _Service!", "ping: String!", "type Mutation"} {
		if !strings.Contains(common, want) {
			t.Errorf("common.graphqls lacks %q", want)
		}
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "agent_node.graphqls")), "extend type AgentNode") {
		t.Error("the extension stays an extension in its entity file")
	}
}

func TestSplitIsRepeatable(t *testing.T) {
	root := setup(t)
	before := readFile(t, filepath.Join(root, gqlDir, "user_v2.graphqls"))
	stale := filepath.Join(root, gqlDir, "gone.graphqls")
	if err := os.WriteFile(stale, []byte("scalar Gone\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"split", "--root", root}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("split keeps a file it does not write")
	}
	if got := readFile(t, filepath.Join(root, gqlDir, "user_v2.graphqls")); got != before {
		t.Error("a second split changed the output")
	}
}

func TestSplitRoundTrip(t *testing.T) {
	root := setup(t)
	gql, err := gqlRoundTrip(root)
	if err != nil || len(gql) > 0 {
		t.Fatalf("graphql: %v %v", gql, err)
	}
	rest, err := restRoundTrip(root)
	if err != nil || len(rest) > 0 {
		t.Fatalf("openapi: %v %v", rest, err)
	}
}

func TestSplitFailsWhenTheMergeDiffers(t *testing.T) {
	root := setup(t)
	replaceInFile(t, filepath.Join(root, gqlDir, "user_v2.graphqls"), "name: String!\n}", "name: Int!\n}")
	diffs, err := gqlRoundTrip(root)
	if err != nil || len(diffs) != 1 || !strings.Contains(diffs[0], "type UserV2 differs") {
		t.Fatalf("diffs = %v, err = %v", diffs, err)
	}
}

func TestCheckPassesRightAfterSplit(t *testing.T) {
	root := setup(t)
	if err := run([]string{"check", "--root", root}); err != nil {
		t.Fatal(err)
	}
}

func TestCheckGQLDeleteAndReplace(t *testing.T) {
	root := setup(t)
	if err := os.Remove(filepath.Join(root, gqlDir, "user_v2.graphqls")); err != nil {
		t.Fatal(err)
	}
	// ModelDeployment.owner still points at the deleted UserV2.
	err := run([]string{"check", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "UserV2") {
		t.Fatalf("dangling reference: %v", err)
	}

	newSchema := filepath.Join(root, gqlNewDir, "user.graphqls")
	if err := os.MkdirAll(filepath.Dir(newSchema), 0o755); err != nil {
		t.Fatal(err)
	}
	src := "type User implements Node {\n  id: ID!\n}\n\nextend type Query {\n  user(id: ID!): User\n}\n"
	if err := os.WriteFile(newSchema, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	err = run([]string{"check", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "UserV2") {
		t.Fatalf("reference not re-pointed: %v", err)
	}
	replaceInFile(t, filepath.Join(root, gqlDir, "model_deployment.graphqls"), "owner: UserV2", "owner: User")
	if err := run([]string{"check", "--root", root}); err != nil {
		t.Fatal(err)
	}
}

func TestCheckGQLDuplicateType(t *testing.T) {
	root := setup(t)
	newSchema := filepath.Join(root, gqlNewDir, "user.graphqls")
	if err := os.MkdirAll(filepath.Dir(newSchema), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newSchema, []byte("type UserV2 {\n  id: ID!\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"check", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "type UserV2 is defined in") {
		t.Fatalf("duplicate: %v", err)
	}
}

func TestCheckGQLInvalidSchema(t *testing.T) {
	root := setup(t)
	replaceInFile(t, filepath.Join(root, gqlDir, "model_deployment.graphqls"), "status: DeploymentStatus!", "status: NoSuchType!")
	err := run([]string{"check", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "NoSuchType") {
		t.Fatalf("undefined type: %v", err)
	}
}

func TestCheckRESTDeleteAndReplace(t *testing.T) {
	root := setup(t)
	replaceInFile(t, filepath.Join(root, restDir, "projects.yaml"), "#/components/schemas/ProjectList", "#/components/schemas/UserList")
	if err := run([]string{"check", "--root", root}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, restDir, "users.yaml")); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"check", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "schema UserList is referenced but defined in no file") {
		t.Fatalf("dangling reference: %v", err)
	}
	// A new source defines the schema; the legacy reference now resolves.
	newFile := filepath.Join(root, restNewDir, "users.yaml")
	if err := os.MkdirAll(filepath.Dir(newFile), 0o755); err != nil {
		t.Fatal(err)
	}
	src := "paths: {}\ncomponents:\n  schemas:\n    UserList:\n      type: object\n"
	if err := os.WriteFile(newFile, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"check", "--root", root}); err != nil {
		t.Fatal(err)
	}
}

func writeNewREST(t *testing.T, root, src string) {
	t.Helper()
	newFile := filepath.Join(root, restNewDir, "pages.yaml")
	if err := os.MkdirAll(filepath.Dir(newFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFile, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckRESTSharedSchemaIdentical(t *testing.T) {
	root := setup(t)
	writeNewREST(t, root, "paths: {}\ncomponents:\n  schemas:\n    Page:\n      properties:\n        total:\n          type: integer\n      type: object\n")
	if err := run([]string{"check", "--root", root}); err != nil {
		t.Fatalf("identical shared schema: %v", err)
	}
}

func TestCheckRESTSharedSchemaDiffers(t *testing.T) {
	root := setup(t)
	writeNewREST(t, root, "paths: {}\ncomponents:\n  schemas:\n    Page:\n      type: object\n")
	err := run([]string{"check", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "schema Page is defined differently in") {
		t.Fatalf("different definition: %v", err)
	}
}

func TestCheckRESTSamePathMethodOnBothSides(t *testing.T) {
	root := setup(t)
	writeNewREST(t, root, "paths:\n  /v2/users/search:\n    post:\n      responses: {}\n")
	err := run([]string{"check", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "POST /v2/users/search is defined in") {
		t.Fatalf("duplicate operation: %v", err)
	}
}

func TestRESTSplitLayout(t *testing.T) {
	root := setup(t)
	dir := filepath.Join(root, restDir)
	for _, f := range []string{"users.yaml", "projects.yaml", "deployments-revision-presets.yaml", "root.yaml", "components/Page.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	users := readFile(t, filepath.Join(dir, "users.yaml"))
	if !strings.Contains(users, "SearchInput:") || !strings.Contains(users, "UserList:") || strings.Contains(users, "Page:") {
		t.Errorf("users.yaml holds its own schemas only:\n%s", users)
	}
	if strings.Contains(readFile(t, filepath.Join(dir, "root.yaml")), "/folders") {
		t.Error("a path outside /v2 is split")
	}
}

func TestSplitKeepsLargeIntegersAndFloats(t *testing.T) {
	root := setup(t)
	users := readFile(t, filepath.Join(root, restDir, "users.yaml"))
	for _, want := range []string{"9223372036854775807", "0.5"} {
		if !strings.Contains(users, want) {
			t.Errorf("users.yaml lost %s", want)
		}
	}
}

func TestLineDiff(t *testing.T) {
	got := lineDiff("a\nb\nc", "a\nx\nc")
	if got != "- b\n+ x" {
		t.Errorf("lineDiff = %q", got)
	}
}

func writeNewGQL(t *testing.T, root, name, src string) {
	t.Helper()
	p := filepath.Join(root, gqlNewDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckGQLSharedDefinitions(t *testing.T) {
	root := setup(t)
	writeNewGQL(t, root, "common.graphqls", "scalar UUID\n\ntype Query {\n  health: Boolean\n}\n")
	if err := run([]string{"check", "--root", root}); err != nil {
		t.Fatalf("a root type and an identical scalar on both sides: %v", err)
	}

	writeNewGQL(t, root, "common.graphqls", "type Query {\n  ping: String!\n}\n")
	err := run([]string{"check", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "field Query.ping is defined in") {
		t.Fatalf("same root field on both sides: %v", err)
	}

	writeNewGQL(t, root, "common.graphqls", "scalar UUID @specifiedBy(url: \"https://example.com\")\n")
	err = run([]string{"check", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "type UUID is defined in") {
		t.Fatalf("scalar defined differently: %v", err)
	}

	writeNewGQL(t, root, "common.graphqls", "type PageInfo {\n  hasNext: Boolean!\n}\n")
	err = run([]string{"check", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "type PageInfo is defined in") {
		t.Fatalf("other type on both sides: %v", err)
	}
}

func TestCheckGQLDirectiveDefinedDifferently(t *testing.T) {
	root := setup(t)
	writeNewGQL(t, root, "common.graphqls", "directive @key(fields: Int!) on OBJECT\n")
	err := run([]string{"check", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "directive @key is defined differently") {
		t.Fatalf("directive: %v", err)
	}
}

func TestCheckGQLDropsEmptyRoot(t *testing.T) {
	root := setup(t)
	legacy := filepath.Join(root, gqlDir)
	if err := os.Remove(filepath.Join(legacy, "user_v2.graphqls")); err != nil {
		t.Fatal(err)
	}
	replaceInFile(t, filepath.Join(legacy, "model_deployment.graphqls"), "owner: UserV2\n", "")
	replaceInFile(t, filepath.Join(legacy, "common.graphqls"), "type Mutation {\n  noop: Boolean\n}", "type Mutation")
	if err := run([]string{"check", "--root", root}); err != nil {
		t.Fatalf("a root type left without a field: %v", err)
	}
}
