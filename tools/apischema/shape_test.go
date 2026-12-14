package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func gqlShapesOf(t *testing.T, src string) map[string]*shapeType {
	t.Helper()
	doc, err := parseGQL("test.graphqls", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return gqlShapes(doc)
}

func restShapesOf(t *testing.T, src string) map[string]*shapeType {
	t.Helper()
	var schemas object
	if err := yaml.Unmarshal([]byte(src), &schemas); err != nil {
		t.Fatal(err)
	}
	return restShapes(schemas)
}

// wantProblem fails unless a problem holds want; an empty want requires no problem.
func wantProblem(t *testing.T, got []string, want string) {
	t.Helper()
	if want == "" {
		if len(got) != 0 {
			t.Fatalf("unexpected problems: %v", got)
		}
		return
	}
	for _, g := range got {
		if strings.Contains(g, want) {
			return
		}
	}
	t.Fatalf("want a problem with %q, got %v", want, got)
}

const gqlFilters = `
input StringFilter { equals: String = null }
enum State { READY DELETED }
input StateEnumFilter {
  equals: State = null
  in: [State!] = null @goTag(key: "validate", value: "omitnil,min=1")
  notEquals: State = null
  notIn: [State!] = null @goTag(key: "validate", value: "omitnil,min=1")
}
input DomainFilter {
  name: StringFilter = null
  state: StateEnumFilter = null
  size: Int = null @goTag(key: "validate", value: "omitnil,min=1")
}
input ProjectFilter { name: StringFilter = null }
input ProjectRelationFilter {
  some: ProjectFilter = null
  every: ProjectFilter = null
  none: ProjectFilter = null
  exists: Boolean = null
}
input AdminDomainFilter {
  name: StringFilter = null
  state: StateEnumFilter = null
  size: Int = null @goTag(key: "validate", value: "omitnil,min=1")
  AND: [AdminDomainFilter!] = null
  OR: [AdminDomainFilter!] = null
  NOT: [AdminDomainFilter!] = null
  projects: ProjectRelationFilter = null
}
`

func TestGQLFilterRules(t *testing.T) {
	cases := []struct {
		name, from, to, want string
	}{
		{"pass", "", "", ""},
		{"field missing", "  size: Int = null @goTag(key: \"validate\", value: \"omitnil,min=1\")\n  AND:", "  AND:", "AdminDomainFilter.size: missing"},
		{"type differs", "name: StringFilter = null\n  state: StateEnumFilter = null\n  size: Int = null @goTag(key: \"validate\", value: \"omitnil,min=1\")\n  AND", "name: String = null\n  state: StateEnumFilter = null\n  size: Int = null @goTag(key: \"validate\", value: \"omitnil,min=1\")\n  AND", "AdminDomainFilter.name: type String"},
		{"default differs", "AdminDomainFilter {\n  name: StringFilter = null", "AdminDomainFilter {\n  name: StringFilter", "AdminDomainFilter.name: default"},
		{"tag differs", "value: \"omitnil,min=1\")\n  AND", "value: \"omitnil\")\n  AND", "AdminDomainFilter.size: validate tag"},
		{"field not allowed", "  projects: ProjectRelationFilter = null", "  extra: String = null", "AdminDomainFilter.extra: only the fields of DomainFilter"},
		{"AND of another type", "AND: [AdminDomainFilter!]", "AND: [DomainFilter!]", "AdminDomainFilter.AND: only the fields"},
		{"list of an enum", "state: StateEnumFilter = null\n  size", "state: [State!] = null\n  size", "DomainFilter.state: a list of the enum State is not a filter"},
		{"relation field of another shape", "projects: ProjectRelationFilter", "projects: [ProjectRelationFilter!]", "AdminDomainFilter.projects: only the fields"},
		{"AND in the base", "input ProjectFilter { name: StringFilter = null }", "input ProjectFilter { name: StringFilter = null AND: [ProjectFilter!] = null }", "ProjectFilter.AND: a Filter holds no AND"},
		{"relation field in the base", "input ProjectFilter { name: StringFilter = null }", "input ProjectFilter { name: StringFilter = null p: ProjectRelationFilter = null }", "ProjectFilter.p: a Filter holds no AND"},
		{"relation target", "some: ProjectFilter", "some: DomainFilter", "ProjectRelationFilter.some: a relation filter"},
		{"relation extra field", "exists: Boolean", "any: ProjectFilter", "ProjectRelationFilter.any: a relation filter"},
		{"relation exists type", "exists: Boolean", "exists: Int", "ProjectRelationFilter.exists"},
		{"scoped without a base", "input AdminDomainFilter", "input ScopedUserFilter { name: StringFilter = null }\ninput AdminDomainFilter", "ScopedUserFilter has no UserFilter"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := gqlFilters
			if c.from != "" {
				if !strings.Contains(src, c.from) {
					t.Fatalf("source has no %q", c.from)
				}
				src = strings.Replace(src, c.from, c.to, 1)
			}
			wantProblem(t, filterProblems("graphql", gqlShapesOf(t, src)), c.want)
		})
	}
}

const restFilters = `
State:
  type: string
  enum: [ready, deleted]
DomainFilter:
  type: object
  properties:
    name: {$ref: '#/components/schemas/StringFilter'}
StringFilter:
  type: object
  properties:
    equals: {type: string}
AdminDomainFilter:
  allOf:
  - $ref: '#/components/schemas/DomainFilter'
  - type: object
    properties:
      AND:
        type: array
        items: {$ref: '#/components/schemas/AdminDomainFilter'}
      projects: {$ref: '#/components/schemas/ProjectRelationFilter'}
ProjectFilter:
  type: object
ProjectRelationFilter:
  type: object
  properties:
    some: {$ref: '#/components/schemas/ProjectFilter'}
    exists: {type: boolean}
`

func TestRESTFilterRules(t *testing.T) {
	cases := []struct {
		name, from, to, want string
	}{
		{"pass", "", "", ""},
		{"list of an enum", "    name: {$ref: '#/components/schemas/StringFilter'}\nStringFilter", "    state: {type: array, items: {$ref: '#/components/schemas/State'}}\nStringFilter", "DomainFilter.state: a list of the enum State is not a filter"},
		{"base not referenced", "  - $ref: '#/components/schemas/DomainFilter'\n", "", "AdminDomainFilter needs an allOf member $ref DomainFilter"},
		{"field not allowed", "      projects:", "      name: {type: string}\n      projects:", "AdminDomainFilter.name: only the fields"},
		{"AND of another type", "items: {$ref: '#/components/schemas/AdminDomainFilter'}", "items: {$ref: '#/components/schemas/DomainFilter'}", "AdminDomainFilter.AND: only the fields"},
		{"AND in the base", "    name: {$ref: '#/components/schemas/StringFilter'}\nStringFilter", "    NOT: {type: array, items: {type: string}}\nStringFilter", "DomainFilter.NOT: a Filter holds no AND"},
		{"relation filter field", "some: {$ref: '#/components/schemas/ProjectFilter'}", "some: {$ref: '#/components/schemas/DomainFilter'}", "ProjectRelationFilter.some"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := restFilters
			if c.from != "" {
				if !strings.Contains(src, c.from) {
					t.Fatalf("source has no %q", c.from)
				}
				src = strings.Replace(src, c.from, c.to, 1)
			}
			wantProblem(t, filterProblems("openapi", restShapesOf(t, src)), c.want)
		})
	}
}

func TestNestedListTakesTheBaseFilter(t *testing.T) {
	src := gqlFilters + `
type DomainPage { items: [String!]! }
type Registry { domains(filter: %s = null, limit: Int): DomainPage }
type Query { adminDomains(filter: AdminDomainFilter = null): DomainPage! }
`
	for _, c := range []struct{ filter, want string }{
		{"DomainFilter", ""},
		{"AdminDomainFilter", "Registry.domains(filter): a list under another entity takes DomainFilter, not AdminDomainFilter"},
	} {
		text := strings.Replace(src, "%s", c.filter, 1)
		doc, err := parseGQL("test.graphqls", []byte(text))
		if err != nil {
			t.Fatal(err)
		}
		wantProblem(t, nestedFilterProblems(doc, gqlShapes(doc)), c.want)
	}
}

const gqlPair = `
enum State { READY DELETED }
input StateEnumFilter {
  equals: State = null
  in: [State!] = null @goTag(key: "validate", value: "omitnil,min=1")
  notEquals: State = null
  notIn: [State!] = null @goTag(key: "validate", value: "omitnil,min=1")
}
type Domain implements Node {
  id: ID!
  entityId: UUID!
  createdAt: DateTime!
  note: String
  state: State!
  tags: [String!]!
  children(filter: DomainFilter = null, limit: Int = null): ChildPage!
}
type ChildPage {
  items: [String!]!
}
input DomainFilter {
  entityId: UUIDFilter = null
  limit: Int = null
}
type Unlinked {
  purgedId: ID!
  domainId: UUID!
}
input CreateDomain {
  name: String!
  ok: Boolean! = true
}
`

const restPair = `
State:
  type: string
  enum: [ready, deleted]
Domain:
  type: object
  required: [id, created_at, state, tags]
  properties:
    id: {type: string, format: uuid}
    created_at: {type: string, format: date-time}
    note: {type: string, nullable: true}
    state: {$ref: '#/components/schemas/State'}
    tags: {type: array, items: {type: string}}
DomainFilter:
  type: object
  properties:
    id: {$ref: '#/components/schemas/UUIDFilter'}
    limit: {type: integer}
Unlinked:
  type: object
  required: [domain_id]
  properties:
    domain_id: {type: string, format: uuid}
CreateDomain:
  type: object
  required: [name]
  properties:
    name: {type: string}
    ok: {type: boolean}
`

func TestGQLRESTPairs(t *testing.T) {
	cases := []struct {
		name, from, to, want string
	}{
		{"pass", "", "", ""},
		{"name differs", "created_at:", "createdAt:", "Domain.created_at: missing"},
		{"type differs", "created_at: {type: string, format: date-time}", "created_at: {type: string}", "Domain.created_at: type DateTime in GraphQL, String in REST"},
		{"uuid is not a string", "id: {type: string, format: uuid}", "id: {type: string}", "Domain.id: type UUID in GraphQL, String in REST"},
		{"list differs", "tags: {type: array, items: {type: string}}", "tags: {type: array, items: {type: integer}}", "Domain.tags: type [String]"},
		{"required differs", "required: [id, created_at, state, tags]", "required: [id, created_at, state]", "Domain.tags: required true in GraphQL, false in REST"},
		{"optional marked required", "required: [name]", "required: [name, ok]", "CreateDomain.ok: required false in GraphQL, true in REST"},
		{"enum value differs", "enum: [ready, deleted]", "enum: [ready, gone]", "State: enum values deleted,ready in GraphQL"},
		{"REST only property", "    note:", "    extra: {type: string}\n    note:", "Domain.extra: REST only"},
		{"kind differs", "State:\n  type: string\n  enum: [ready, deleted]", "State:\n  type: object", "State: GraphQL has enum"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rest := restPair
			if c.from != "" {
				if !strings.Contains(rest, c.from) {
					t.Fatalf("source has no %q", c.from)
				}
				rest = strings.Replace(rest, c.from, c.to, 1)
			}
			gql := gqlShapesOf(t, gqlPair)
			got := pairProblems(gql, restShapesOf(t, rest))
			wantProblem(t, got, c.want)
		})
	}
}

func TestRESTAllOfFieldsAreCompared(t *testing.T) {
	gql := gqlShapesOf(t, "input A { x: String! }\ninput B { x: String! y: Int = null }")
	rest := restShapesOf(t, `
A:
  type: object
  required: [x]
  properties:
    x: {type: string}
B:
  allOf:
  - $ref: '#/components/schemas/A'
  - type: object
    properties:
      y: {type: integer}
`)
	wantProblem(t, pairProblems(gql, rest), "")
	rest["B"].Parents = nil
	wantProblem(t, pairProblems(gql, rest), "B.x: missing")
}

// newSources writes a new GraphQL and OpenAPI source under the legacy testdata root.
func newSources(t *testing.T, gql, rest string) string {
	t.Helper()
	root := setup(t)
	for path, text := range map[string]string{
		filepath.Join(root, gqlNewDir, "thing.graphqls"): gql,
		filepath.Join(root, restNewDir, "things.yaml"):   rest,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestCheckRunsTheShapeRules(t *testing.T) {
	gql := "directive @goTag(key: String!, value: String) on INPUT_FIELD_DEFINITION | FIELD_DEFINITION\ninput ThingFilter { name: String = null }\ninput AdminThingFilter { name: String = null AND: [AdminThingFilter!] = null @goTag(key: \"validate\", value: \"omitnil,min=1,dive\") }\n"
	rest := `paths: {}
components:
  schemas:
    ThingFilter:
      type: object
      properties:
        name: {type: string}
    AdminThingFilter:
      allOf:
      - $ref: '#/components/schemas/ThingFilter'
      - type: object
        properties:
          AND:
            type: array
            minItems: 1
            items: {$ref: '#/components/schemas/AdminThingFilter'}
            x-oapi-codegen-extra-tags: {validate: 'omitnil,min=1,dive'}
`
	if err := run([]string{"check", "--root", newSources(t, gql, rest)}); err != nil {
		t.Fatal(err)
	}
	badGQL := strings.Replace(gql, "AND: [AdminThingFilter!]", "extra: String = null AND: [AdminThingFilter!]", 1)
	err := run([]string{"check", "--root", newSources(t, badGQL, rest)})
	if err == nil || !strings.Contains(err.Error(), "AdminThingFilter.extra") {
		t.Fatalf("filter rule: %v", err)
	}
	badREST := strings.Replace(rest, "name: {type: string}", "name: {type: integer}", 1)
	err = run([]string{"check", "--root", newSources(t, gql, badREST)})
	if err == nil || !strings.Contains(err.Error(), "ThingFilter.name: type String in GraphQL, Int in REST") {
		t.Fatalf("pair rule: %v", err)
	}
}

func TestGQLShapesLeaveOutAReferenceToAnEntity(t *testing.T) {
	got := gqlShapesOf(t, `
interface Node { id: ID! }
type Registry implements Node { id: ID! name: String! }
type Image implements Node {
  id: ID!
  registry: Registry
  registries: [Registry!]!
  label: String
}
`)
	var names []string
	for _, f := range got["Image"].Fields {
		names = append(names, f.Name)
	}
	if want := "id registries label"; strings.Join(names, " ") != want {
		t.Errorf("fields = %v, want %s", names, want)
	}
}

func TestAJSONFieldIsAnObjectInREST(t *testing.T) {
	gql := gqlShapesOf(t, `
scalar JSON
type Row { settings: JSON! extra: JSON }
`)
	for _, f := range gql["Row"].Fields {
		if f.Type != "Object" {
			t.Errorf("%s has the type %s, want Object", f.Name, f.Type)
		}
	}
	rest := restShapesOf(t, `
Row:
  type: object
  properties:
    settings:
      type: object
      additionalProperties: true
    extra:
      type: object
      nullable: true
  required: [settings]
`)
	for i, f := range gql["Row"].Fields {
		want := rest["Row"].Fields[1-i]
		if msg := sameRestField(f, want); msg != "" {
			t.Errorf("%s: %s", f.Name, msg)
		}
	}
}
