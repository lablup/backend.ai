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

func TestMergeDropsCodeGenerationDirectives(t *testing.T) {
	root := mergeFixture(t)
	writeFile(t, filepath.Join(root, gqlNewDir, "tag.graphqls"), `directive @goTag(key: String!, value: String) on INPUT_FIELD_DEFINITION
directive @goField(forceResolver: Boolean) on INPUT_FIELD_DEFINITION | FIELD_DEFINITION
directive @goModel(model: String) on OBJECT | INPUT_OBJECT
directive @goEmbedInterface on INTERFACE
input TagInput @goModel(model: "x.Tag") @oneOf {
  a: String @goTag(key: "validate", value: "required") @goField(forceResolver: true)
  b: String
}
extend type Query { tag(input: TagInput!): String }
`)
	if err := merge(root); err != nil {
		t.Fatal(err)
	}
	gql := string(readMerged(t, root, mergedGQL))
	for _, name := range []string{"goTag", "goField", "goModel", "goEmbedInterface"} {
		if strings.Contains(gql, name) {
			t.Errorf("the merged GraphQL still has %s", name)
		}
	}
	if !strings.Contains(gql, "input TagInput @oneOf {") {
		t.Errorf("the merged GraphQL lost @oneOf:\n%s", gql)
	}
	if !strings.Contains(gql, "directive @oneOf on INPUT_OBJECT") {
		t.Errorf("the merged GraphQL uses @oneOf without defining it:\n%s", gql)
	}
}

func TestMergeDeclaresEveryUsedDirective(t *testing.T) {
	root := mergeFixture(t)
	writeFile(t, filepath.Join(root, gqlNewDir, "tag.graphqls"), "input TagInput @oneOf { a: String b: String @deprecated }\nextend type Query { tag(input: TagInput!): String }\n")
	if err := merge(root); err != nil {
		t.Fatal(err)
	}
	doc, err := parseGQL(mergedGQL, readMerged(t, root, mergedGQL))
	if err != nil {
		t.Fatal(err)
	}
	defined := map[string]bool{"skip": true, "include": true, "deprecated": true, "specifiedBy": true}
	for _, d := range doc.Directives {
		defined[d.Name] = true
	}
	for name := range usedDirectives(doc) {
		if !defined[name] {
			t.Errorf("the merged GraphQL uses @%s without a definition", name)
		}
	}
}

func TestMergeRejectsUndefinedDirective(t *testing.T) {
	root := mergeFixture(t)
	writeFile(t, filepath.Join(root, gqlNewDir, "tag.graphqls"), "type Tag @unknown { id: ID! }\nextend type Query { tag: Tag }\n")
	if err := merge(root); err == nil {
		t.Fatal("a directive with no definition was merged")
	}
}

func TestMergeDropsGeneratorExtensionKeys(t *testing.T) {
	root := mergeFixture(t)
	writeFile(t, filepath.Join(root, restNewDir, "tags.yaml"), `paths:
  /v2/tags:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Tag'
components:
  schemas:
    Tag:
      type: object
      x-go-name: TagX
      x-order: 1
      properties:
        name:
          type: string
          maxLength: 64
          x-oapi-codegen-extra-tags:
            validate: max=64
        kind:
          type: string
          enum: [a, b]
          x-enum-varnames: [A, B]
          x-omitempty: true
`)
	if err := merge(root); err != nil {
		t.Fatal(err)
	}
	rest := string(readMerged(t, root, mergedREST))
	for _, key := range []string{"x-go-name", "x-oapi-codegen-extra-tags", "x-enum-varnames", "x-omitempty"} {
		if strings.Contains(rest, key) {
			t.Errorf("the merged OpenAPI still has %s", key)
		}
	}
	for _, want := range []string{"maxLength: 64", "x-order: 1"} {
		if !strings.Contains(rest, want) {
			t.Errorf("the merged OpenAPI lost %q", want)
		}
	}
}
