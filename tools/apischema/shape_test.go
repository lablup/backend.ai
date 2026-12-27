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
    ok: {type: boolean, default: true}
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

func TestFieldIDAndEntityIDNames(t *testing.T) {
	cases := []struct {
		name, gql, rest, want string
	}{
		{"entityId of an entity is id",
			"type A implements Node { id: ID! entityId: UUID! }\ninput AFilter { entityId: UUIDFilter = null }",
			"A: {type: object, required: [id], properties: {id: {type: string, format: uuid}}}\nAFilter: {type: object, properties: {id: {$ref: '#/components/schemas/UUIDFilter'}}}", ""},
		{"fieldId is id and entityId is entity_id beside it",
			"type A implements Node { id: ID! fieldId: UUID! entityId: UUID! }\ninput AdminAFilter { fieldId: UUIDFilter = null entityId: UUIDFilter = null }\ninput AFilter { fieldId: UUIDFilter = null entityId: UUIDFilter = null }",
			"A: {type: object, required: [id, entity_id], properties: {id: {type: string, format: uuid}, entity_id: {type: string, format: uuid}}}\nAFilter: {type: object, properties: {id: {$ref: '#/components/schemas/UUIDFilter'}, entity_id: {$ref: '#/components/schemas/UUIDFilter'}}}\nAdminAFilter: {allOf: [{$ref: '#/components/schemas/AFilter'}, {type: object, properties: {}}]}", ""},
		{"fieldId alone is id",
			"type A implements Node { id: ID! fieldId: UUID! }",
			"A: {type: object, required: [id], properties: {id: {type: string, format: uuid}}}", ""},
		{"fieldId written as field_id",
			"type A implements Node { id: ID! fieldId: UUID! }",
			"A: {type: object, required: [field_id], properties: {field_id: {type: string, format: uuid}}}", "A.id: missing"},
		{"an id of its own keeps entityId as entity_id",
			"type A { id: UUID! entityId: UUID }",
			"A: {type: object, required: [id], properties: {id: {type: string, format: uuid}, entity_id: {type: string, format: uuid, nullable: true}}}", ""},
		{"entityId written as id beside an id of its own",
			"type A { id: UUID! entityId: UUID }",
			"A: {type: object, required: [id], properties: {id: {type: string, format: uuid}}}", "A.entity_id: missing"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			gql := gqlShapesOf(t, "scalar UUID\ninput UUIDFilter { equals: UUID = null }\n"+c.gql)
			rest := restShapesOf(t, c.rest)
			wantProblem(t, pairProblems(gql, rest), c.want)
		})
	}
}

func TestBigIntIsInt64(t *testing.T) {
	gql := gqlShapesOf(t, "scalar BigInt\ninput A { size: BigInt! small: Int! }")
	good := restShapesOf(t, "A: {type: object, required: [size, small], properties: {size: {type: integer, format: int64}, small: {type: integer}}}")
	wantProblem(t, pairProblems(gql, good), "")
	bad := restShapesOf(t, "A: {type: object, required: [size, small], properties: {size: {type: integer}, small: {type: integer}}}")
	wantProblem(t, pairProblems(gql, bad), "A.size: type BigInt in GraphQL, Int in REST")
	bad = restShapesOf(t, "A: {type: object, required: [size, small], properties: {size: {type: integer, format: int64}, small: {type: integer, format: int64}}}")
	wantProblem(t, pairProblems(gql, bad), "A.small: type Int in GraphQL, BigInt in REST")
}

const gqlRefs = `
scalar UUID
interface Node { id: ID! }
type Project implements Node { id: ID! }
type Session implements Node {
  id: ID!
  project: Project
  owner: Project
  ownerId: UUID
  scope: Node
  members(limit: Int): [Project!]!
}
type CreateSessionPayload { session: Session project: Project }
type SessionEdge { node: Session }
`

func TestToOneReferenceIsAnID(t *testing.T) {
	cases := []struct {
		name, rest, want string
	}{
		{"pass", "project_id: {type: string, format: uuid, nullable: true}\n      owner_id: {type: string, format: uuid}\n      scope_type: {type: string}\n      scope_id: {type: string, format: uuid}", ""},
		{"the object is not the id", "project: {$ref: '#/components/schemas/Project'}\n      owner_id: {type: string, format: uuid}\n      scope_type: {type: string}\n      scope_id: {type: string, format: uuid}", "Session.project_id: missing"},
		{"no id for a field with its own id field", "project_id: {type: string, format: uuid}\n      scope_type: {type: string}\n      scope_id: {type: string, format: uuid}", "Session.owner_id: missing"},
		{"a Node needs a type and an id", "project_id: {type: string, format: uuid}\n      owner_id: {type: string, format: uuid}\n      scope_id: {type: string, format: uuid}", "Session.scope_type: missing"},
		{"the object is REST only", "project_id: {type: string, format: uuid}\n      owner_id: {type: string, format: uuid}\n      scope_type: {type: string}\n      scope_id: {type: string, format: uuid}\n      project: {$ref: '#/components/schemas/Project'}", "Session.project: REST only"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rest := "Session:\n  type: object\n  properties:\n    " + strings.ReplaceAll(c.rest, "\n      ", "\n    ") + "\n"
			gql := gqlShapesOf(t, gqlRefs+"\ntype Foo { x: Int }")
			got := pairProblems(gql, restShapesOf(t, rest))
			wantProblem(t, got, c.want)
		})
	}
}

func TestListOfNodesBesideItsIDs(t *testing.T) {
	gql := gqlShapesOf(t, `
scalar UUID
interface Node { id: ID! }
type Agent implements Node { id: ID! }
type Session implements Node {
  id: ID!
  designatedAgents: [Agent!]!
  designatedAgentIds: [UUID!]!
  dependencies: [Session!]!
  dependencyIds: [UUID!]!
  peers: [Agent!]!
}`)
	ids := "designated_agent_ids: {type: array, items: {type: string, format: uuid}}\n    dependency_ids: {type: array, items: {type: string, format: uuid}}\n    "
	peers := "peers: {type: array, items: {$ref: '#/components/schemas/Agent'}}"
	rest := func(props string) map[string]*shapeType {
		return restShapesOf(t, "Session:\n  type: object\n  required: [designated_agent_ids, dependency_ids, peers]\n  properties:\n    "+props+"\n")
	}
	wantProblem(t, pairProblems(gql, rest(ids+peers)), "")
	nested := "designated_agents: {type: array, items: {$ref: '#/components/schemas/Agent'}}\n    "
	wantProblem(t, pairProblems(gql, rest(nested+ids+peers)), "Session.designated_agents: REST only")
	wantProblem(t, pairProblems(gql, rest(peers)), "Session.designated_agent_ids: missing")
}

func TestOwnRevisionAndNodeListInREST(t *testing.T) {
	gql := gqlShapesOf(t, `
interface Node { id: ID! }
type DeviceModel implements Node { id: ID! }
type RecipeRevision implements Node { id: ID! }
type Recipe implements Node {
  id: ID!
  currentRevision: RecipeRevision!
  deviceModels: [DeviceModel!]!
}`)
	rest := func(revision, models string) map[string]*shapeType {
		return restShapesOf(t, "Recipe: {type: object, required: ["+revision+", "+models+"], properties: {"+
			map[string]string{
				"current_revision":    "current_revision: {$ref: '#/components/schemas/RecipeRevision'}",
				"current_revision_id": "current_revision_id: {type: string, format: uuid}",
			}[revision]+", "+
			map[string]string{
				"device_models":    "device_models: {type: array, items: {$ref: '#/components/schemas/DeviceModel'}}",
				"device_model_ids": "device_model_ids: {type: array, items: {type: string, format: uuid}}",
			}[models]+"}}")
	}
	wantProblem(t, pairProblems(gql, rest("current_revision", "device_model_ids")), "")
	wantProblem(t, pairProblems(gql, rest("current_revision_id", "device_models")), "")
}

func TestOnlyANonNullRevisionOfTheEntityIsNested(t *testing.T) {
	for name, c := range map[string]struct{ fields, held string }{
		"a revision of another entity":  {"currentRevision: DeploymentRevision!", "DeploymentRevision"},
		"a nullable revision":           {"currentRevision: SessionRevision", "SessionRevision"},
		"a revision with its id beside": {"currentRevision: SessionRevision! currentRevisionId: UUID!", "SessionRevision"},
	} {
		t.Run(name, func(t *testing.T) {
			gql := gqlShapesOf(t, `
scalar UUID
interface Node { id: ID! }
type SessionRevision implements Node { id: ID! }
type DeploymentRevision implements Node { id: ID! }
type Session implements Node { id: ID! `+c.fields+` }`)
			rest := restShapesOf(t, "Session: {type: object, required: [current_revision], properties: {current_revision: {$ref: '#/components/schemas/"+c.held+"'}}}")
			wantProblem(t, pairProblems(gql, rest), "Session.current_revision: REST only")
		})
	}
}

func TestOneIDPerReference(t *testing.T) {
	gql := gqlShapesOf(t, `
scalar UUID
interface Node { id: ID! }
type User implements Node { id: ID! }
type Role implements Node {
  id: ID!
  grantedByUser: User
  grantedBy: UUID
  sharer: User
  sharerUserId: UUID
}`)
	one := "Role: {type: object, properties: {granted_by: {type: string, format: uuid}, sharer_user_id: {type: string, format: uuid}}}"
	wantProblem(t, pairProblems(gql, restShapesOf(t, one)), "")
	two := "Role: {type: object, properties: {granted_by: {type: string, format: uuid}, granted_by_user_id: {type: string, format: uuid}, sharer_user_id: {type: string, format: uuid}}}"
	wantProblem(t, pairProblems(gql, restShapesOf(t, two)), "Role.granted_by_user_id: REST only")
	two = "Role: {type: object, properties: {granted_by: {type: string, format: uuid}, sharer_user_id: {type: string, format: uuid}, sharer_id: {type: string, format: uuid}}}"
	wantProblem(t, pairProblems(gql, restShapesOf(t, two)), "Role.sharer_id: REST only")
}

func TestEntityIDBesideEntityType(t *testing.T) {
	gql := gqlShapesOf(t, "scalar UUID\ninput Target { entityType: String! entityId: UUID! }")
	wantProblem(t, pairProblems(gql, restShapesOf(t, "Target: {type: object, required: [entity_type, entity_id], properties: {entity_type: {type: string}, entity_id: {type: string, format: uuid}}}")), "")
	wantProblem(t, pairProblems(gql, restShapesOf(t, "Target: {type: object, required: [entity_type, id], properties: {entity_type: {type: string}, id: {type: string, format: uuid}}}")), "Target.entity_id: missing")
}

func TestToOneReferenceIsNullable(t *testing.T) {
	gql := gqlShapesOf(t, `
interface Node { id: ID! }
type Project implements Node { id: ID! }
type DeploymentRevision implements Node { id: ID! }
type Deployment implements Node {
  id: ID!
  project: Project!
  currentRevision: DeploymentRevision!
  domain: Project
}`)
	got := refNullableProblems(gql)
	if len(got) != 1 || !strings.Contains(got[0], "Deployment.project") {
		t.Fatalf("problems = %v", got)
	}
}

func TestEveryResolverFieldIsRegistered(t *testing.T) {
	doc, err := parseGQL("test.graphqls", []byte(`
interface Node { id: ID! }
type Project implements Node { id: ID! }
type ProjectPage { items: [Project!]! }
type Info { size: Int! }
type Domain implements Node {
  id: ID!
  name: String!
  info: Info!
  project: Project
  projects(limit: Int): ProjectPage!
  members: ProjectPage!
}
type CreatePayload { project: Project }
type Query { domain: Domain }`))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	cfg := filepath.Join(root, gqlgenConfig)
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(models string) {
		if err := os.WriteFile(cfg, []byte("models:\n"+models), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("  Domain:\n    fields:\n      project:\n        resolver: true\n      projects:\n        resolver: true\n")
	got, err := resolverProblems(root, doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.Contains(got[0], "Domain.members") {
		t.Fatalf("problems = %v", got)
	}
	write("  Domain:\n    fields:\n      project:\n        resolver: true\n      projects:\n        resolver: true\n      members:\n        resolver: true\n")
	if got, _ = resolverProblems(root, doc); len(got) != 0 {
		t.Fatalf("problems = %v", got)
	}
}

func TestRESTDefaultIsComparedWithTheGraphQLDefault(t *testing.T) {
	gql := gqlShapesOf(t, "enum Role { USER ADMIN }\ninput A { on: Boolean = true off: Boolean = false role: Role = USER note: String = null tags: [String!] = [] pair: [String!] = [\"a\", \"b\"] }")
	rest := func(props string) map[string]*shapeType {
		return restShapesOf(t, "Role: {type: string, enum: [user, admin]}\nA:\n  type: object\n  properties:\n    "+props+"\n")
	}
	const same = "on: {type: boolean, default: true}\n    off: {type: boolean, default: false}\n    role: {$ref: '#/components/schemas/Role', default: user}\n    note: {type: string}\n    tags: {type: array, items: {type: string}, default: []}\n    pair: {type: array, items: {type: string}, default: [a, b]}"
	wantProblem(t, pairProblems(gql, rest(same)), "")
	for name, c := range map[string]struct{ from, to, want string }{
		"no default":        {"on: {type: boolean, default: true}", "on: {type: boolean}", `A.on: default "true" in GraphQL, "" in REST`},
		"different value":   {"off: {type: boolean, default: false}", "off: {type: boolean, default: true}", `A.off: default "false" in GraphQL, "true" in REST`},
		"different enum":    {"default: user", "default: admin", `A.role: default "\"user\"" in GraphQL, "\"admin\"" in REST`},
		"default on a null": {"note: {type: string}", "note: {type: string, default: x}", `A.note: default "" in GraphQL, "\"x\"" in REST`},
		"different list":    {"default: []", "default: [a]", `A.tags: default "[]" in GraphQL, "[\"a\"]" in REST`},
		"list of two":       {"default: [a, b]", "default: [b, a]", `A.pair: default "[\"a\",\"b\"]" in GraphQL, "[\"b\",\"a\"]" in REST`},
	} {
		t.Run(name, func(t *testing.T) {
			wantProblem(t, pairProblems(gql, rest(strings.Replace(same, c.from, c.to, 1))), c.want)
		})
	}
}
