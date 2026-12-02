package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func mergeFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	gql := filepath.Join(root, gqlNewDir)
	writeFile(t, filepath.Join(gql, "common.graphqls"), "type Query { node(id: ID!): Node }\ninterface Node { id: ID! }\n")
	writeFile(t, filepath.Join(gql, "domain.graphqls"), "type Domain implements Node { id: ID! name: String! }\nextend type Query { domain(id: ID!): Domain }\n")
	writeFile(t, filepath.Join(gql, "project.graphqls"), "type Project implements Node { id: ID! }\nextend type Query { project(id: ID!): Project }\n")
	rest := filepath.Join(root, restNewDir)
	writeFile(t, filepath.Join(rest, restComponents, "Problem.yaml"), "Problem:\n  type: object\n")
	for _, tag := range []string{"domains", "projects"} {
		writeFile(t, filepath.Join(rest, tag+".yaml"), `paths:
  /v2/`+tag+`:
    get:
      responses:
        "404":
          content:
            application/problem+json:
              schema:
                $ref: '#/components/schemas/Problem'
`)
	}
	return root
}

func readMerged(t *testing.T, root, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestMergeWritesBothFiles(t *testing.T) {
	root := mergeFixture(t)
	if err := merge(root); err != nil {
		t.Fatal(err)
	}
	gqlData := readMerged(t, root, mergedGQL)
	gql := string(gqlData)
	if !strings.HasPrefix(gql, "# Code generated") {
		t.Error("the GraphQL file has no generated header")
	}
	doc, err := parseGQL(mergedGQL, gqlData)
	if err != nil {
		t.Fatalf("the merged GraphQL does not parse: %v", err)
	}
	if err := validateGQL(doc); err != nil {
		t.Errorf("the merged GraphQL is invalid: %v", err)
	}
	for _, want := range []string{"type Domain ", "type Project ", "domain(id: ID!)", "project(id: ID!)", "node(id: ID!)"} {
		if !strings.Contains(gql, want) {
			t.Errorf("the merged GraphQL lacks %q", want)
		}
	}

	restData := readMerged(t, root, mergedREST)
	if !strings.HasPrefix(string(restData), "# Code generated") {
		t.Error("the OpenAPI file has no generated header")
	}
	var rest object
	if err := yaml.Unmarshal(restData, &rest); err != nil {
		t.Fatalf("the merged OpenAPI does not parse: %v", err)
	}
	if rest["openapi"] != bundleOpenAPI {
		t.Errorf("openapi = %v", rest["openapi"])
	}
	paths := rest["paths"].(object)
	for _, p := range []string{"/v2/domains", "/v2/projects"} {
		if _, ok := paths[p]; !ok {
			t.Errorf("the merged OpenAPI lacks %s", p)
		}
	}
	if n := strings.Count(string(restData), "\n    Problem:\n"); n != 1 {
		t.Errorf("the shared schema Problem is defined %d times", n)
	}
}

func TestMergeIsDeterministic(t *testing.T) {
	root := mergeFixture(t)
	read := func() [2]string {
		if err := merge(root); err != nil {
			t.Fatal(err)
		}
		return [2]string{string(readMerged(t, root, mergedGQL)), string(readMerged(t, root, mergedREST))}
	}
	first := read()
	for i := 0; i < 5; i++ {
		if got := read(); got != first {
			t.Fatal("the merged files differ between runs")
		}
	}
}

func TestMergeIgnoresLegacy(t *testing.T) {
	root := mergeFixture(t)
	writeFile(t, filepath.Join(root, gqlDir, "legacy.graphqls"), "type LegacyOnly { id: ID! }\n")
	writeFile(t, filepath.Join(root, restDir, "legacy.yaml"), "paths:\n  /v2/legacy:\n    get: {}\n")
	if err := merge(root); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{mergedGQL, mergedREST} {
		if strings.Contains(strings.ToLower(string(readMerged(t, root, f))), "legacy") {
			t.Errorf("%s holds a legacy definition", f)
		}
	}
}

func TestMergeRejectsDuplicateType(t *testing.T) {
	root := mergeFixture(t)
	writeFile(t, filepath.Join(root, gqlNewDir, "dup.graphqls"), "type Domain { id: ID! }\n")
	if err := merge(root); err == nil {
		t.Fatal("a type defined in two files was merged")
	}
}
