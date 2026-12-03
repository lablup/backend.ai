package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setup copies testdata/api, a snapshot pair and its split files, into a temporary root.
func setup(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(filepath.Join(root, "api"), os.DirFS("testdata/api")); err != nil {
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

func TestCheckPassesOnTheLegacyFiles(t *testing.T) {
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
