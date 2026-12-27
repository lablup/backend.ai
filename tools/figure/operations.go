package main

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// The APIs of an operation.
const (
	apiGraphQL = "graphql"
	apiREST    = "rest"
)

// The actions of an operation.
const (
	actionGet     = "get"
	actionSearch  = "search"
	actionCreate  = "create"
	actionUpdate  = "update"
	actionDelete  = "delete"
	actionRestore = "restore"
	actionPurge   = "purge"
	actionLink    = "link"
)

func actions() []string {
	return []string{actionGet, actionSearch, actionCreate, actionUpdate, actionDelete, actionRestore, actionPurge, actionLink}
}

// operationsFile holds the operations the naming rules do not classify, from the directory of
// the data files. It is in a subdirectory, so no figure is read from it.
const operationsFile = "api/operations.yaml"

// statusUnknown and noPermissions fill the permissions of an operation until they are read
// from the code.
const (
	statusUnknown = "unknown"
	noPermissions = "permissions are not extracted yet"
)

// apiOperation is one operation of a schema: a root field of GraphQL, or a method and a path of
// REST under its operationId.
type apiOperation struct {
	api, name    string
	method, path string // REST
	kind         string // GraphQL: Query, Mutation or Subscription
}

// definitions are the operations of the data file: api, then entity, then action, then names.
type definitions map[string]map[string]map[string][]string

type target struct{ entity, action string }

// loadDefinitions reads the data file. A directory without one defines nothing.
func loadDefinitions(dir string) (definitions, error) {
	raw, err := os.ReadFile(filepath.Join(dir, operationsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return definitions{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out definitions
	if err := yaml.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", operationsFile, err)
	}
	return out, nil
}

// readOperations reads the operations of the v2 schemas, api/schema.graphql and api/openapi.yaml.
func readOperations(root string) ([]apiOperation, error) {
	graphql, err := loadSchema(filepath.Join(root, "api", "schema.graphql"))
	if err != nil {
		return nil, err
	}
	var out []apiOperation
	for _, kind := range []string{"Query", "Mutation", "Subscription"} {
		for _, name := range slices.Sorted(maps.Keys(graphql.schema[kind])) {
			out = append(out, apiOperation{api: apiGraphQL, name: name, kind: kind})
		}
	}
	raw, err := os.ReadFile(filepath.Join(root, "api", "openapi.yaml"))
	if err != nil {
		return nil, err
	}
	var rest struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &rest); err != nil {
		return nil, fmt.Errorf("api/openapi.yaml: %w", err)
	}
	for path, item := range rest.Paths {
		for method, node := range item {
			if !slices.Contains([]string{"get", "put", "post", "delete", "patch"}, method) {
				continue
			}
			var op struct {
				ID string `yaml:"operationId"`
			}
			if err := node.Decode(&op); err != nil {
				return nil, fmt.Errorf("api/openapi.yaml: %s %s: %w", method, path, err)
			}
			out = append(out, apiOperation{
				api: apiREST, name: cmp.Or(op.ID, method+" "+path), method: strings.ToUpper(method), path: path,
			})
		}
	}
	return out, nil
}

// nouns are the names an operation may give an entity, in snake case: the name of the entity and
// the types of its box. A name that two entities have names neither.
type nouns struct {
	one, many map[string]string
}

func newNouns(entities map[string][]string) nouns {
	n := nouns{one: map[string]string{}, many: map[string]string{}}
	for _, entity := range slices.Sorted(maps.Keys(entities)) {
		names := []string{entity}
		for _, t := range entities[entity] {
			names = append(names, snake(t))
		}
		for _, name := range names {
			for m, key := range map[*map[string]string]string{&n.one: name, &n.many: plural(name)} {
				if o, ok := (*m)[key]; ok && o != entity {
					(*m)[key] = ""
				} else {
					(*m)[key] = entity
				}
			}
		}
	}
	return n
}

// cutAny cuts the first of the prefixes the name has.
func cutAny(name string, prefixes ...string) (string, bool) {
	for _, p := range prefixes {
		if rest, ok := strings.CutPrefix(name, p); ok {
			return rest, true
		}
	}
	return name, false
}

// The verbs that are no action themselves.
const (
	verbEnable    = "enable"
	verbDisable   = "disable"
	verbAggregate = "aggregate"
)

// verbAction returns the action of the first word of a mutation or of a REST operation. A GraphQL
// mutation has no get, search or aggregate.
func verbAction(api, verb string) (string, bool) {
	switch verb {
	case verbEnable, verbDisable:
		return actionUpdate, true
	case verbAggregate:
		return actionSearch, api == apiREST
	case actionGet, actionSearch:
		return verb, api == apiREST
	default:
		return verb, slices.Contains(actions(), verb)
	}
}

// classify returns the entity and the action of an operation by its name, or why it has none.
//
// A name is `[access][bulk]<verb>[My]<name>`; access is admin, scoped, my, public or readable,
// and bulk is partialBulk or atomicBulk. The verb is an action, enable or disable for an update,
// or in REST aggregate for a search. The name is that of an entity or of a type of its box,
// plural for a REST search and aggregate. A GraphQL query has no verb: `<name>` is a get,
// `<access><names>` a search and `<access><name>Aggregate[s]` a search. A REST search may name
// the parent it is under (`search<Names>Of<Parent>`).
func (n nouns) classify(op apiOperation) (target, string) {
	name, access := cutAny(snake(op.name), "admin_", "scoped_", "my_", "public_", "readable_")
	name, _ = cutAny(name, "partial_bulk_", "atomic_bulk_")
	if op.kind == "Query" {
		if !access {
			if e := n.one[name]; e != "" {
				return target{e, actionGet}, ""
			}
		} else if e := n.listed(name); e != "" {
			return target{e, actionSearch}, ""
		}
		return target{}, "the query is not the get or the search of an entity"
	}
	verb, rest, _ := strings.Cut(name, "_")
	action, ok := verbAction(op.api, verb)
	if !ok {
		return target{}, "the name does not start with an action"
	}
	rest, _ = cutAny(rest, "my_")
	var entity string
	if action == actionSearch {
		child, parent, under := strings.Cut(strings.TrimSuffix(rest, "_cursor"), "_of_")
		if !under || n.one[parent] != "" {
			entity = n.many[child]
		}
	} else {
		entity = n.one[rest]
	}
	if entity == "" {
		return target{}, "no entity has the name after the action"
	}
	if op.api == apiREST && !fits(op, verb) {
		return target{}, fmt.Sprintf("%s %s does not fit the verb %s", op.method, op.path, verb)
	}
	return target{entity, action}, ""
}

// listed returns the entity a GraphQL query with an access lists or aggregates, or "".
func (n nouns) listed(name string) string {
	if of, ok := strings.CutSuffix(strings.TrimSuffix(name, "s"), "_aggregate"); ok {
		return n.one[of]
	}
	return n.many[strings.TrimSuffix(name, "_connection")]
}

// fits reports whether the method and the path of a REST operation are those of the verb.
func fits(op apiOperation, verb string) bool {
	switch verb {
	case verbAggregate:
		return op.method == "POST" && strings.HasSuffix(op.path, "/aggregate")
	case actionGet:
		return op.method == "GET"
	case actionSearch:
		return op.method == "POST" && (strings.HasSuffix(op.path, "/search") || strings.HasSuffix(op.path, "/search/cursor"))
	case actionUpdate:
		return op.method == "PATCH" || op.method == "PUT" || op.method == "POST"
	case actionDelete, actionPurge:
		return op.method == "POST" || op.method == "DELETE"
	default:
		return op.method == "POST"
	}
}

// classified is the operations of the schemas: those with an entity and an action, and the rest.
type classified struct {
	operations []operation
	rest       []unclassified
}

// classifyOperations gives every operation of the schemas to the operations or to the
// unclassified: by the data file, or else by its name. An entry of the data file that names no
// operation of the schema, no entity or no action, or that the rules give already, is an error.
func classifyOperations(entities map[string][]string, ops []apiOperation, defs definitions) (classified, error) {
	n := newNouns(entities)
	var problems []error
	problem := func(format string, args ...any) {
		problems = append(problems, fmt.Errorf(operationsFile+": "+format, args...))
	}
	defined := map[[2]string]target{}
	for api, byEntity := range defs {
		for entity, byAction := range byEntity {
			if _, ok := entities[entity]; !ok {
				problem("%s: no entity %s", api, entity)
			}
			for action, names := range byAction {
				if !slices.Contains(actions(), action) {
					problem("%s: %s: no action %s", api, entity, action)
				}
				for _, name := range names {
					key := [2]string{api, name}
					if _, ok := defined[key]; ok {
						problem("%s: %s is listed twice", api, name)
					}
					defined[key] = target{entity, action}
				}
			}
		}
	}
	out := classified{operations: []operation{}}
	found := map[[2]string]bool{}
	for _, op := range ops {
		key := [2]string{op.api, op.name}
		if found[key] {
			problems = append(problems, fmt.Errorf("two operations of %s are %s", op.api, op.name))
		}
		found[key] = true
		t, reason := n.classify(op)
		if d, ok := defined[key]; ok {
			if d == t {
				problem("%s: %s is not needed, the rules give the same", op.api, op.name)
			}
			t = d
		}
		if t == (target{}) {
			out.rest = append(out.rest, unclassified{Source: op.api, Name: op.name, Reason: reason})
			continue
		}
		out.operations = append(out.operations, operation{
			API: op.api, Name: op.name, Entity: t.entity, Action: t.action,
			Permissions: []string{}, Status: statusUnknown, Reason: noPermissions, Requirements: []requirement{},
		})
	}
	for key := range defined {
		if !found[key] {
			problem("%s: the schema has no operation %s", key[0], key[1])
		}
	}
	slices.SortFunc(out.operations, func(a, b operation) int {
		return cmp.Or(strings.Compare(a.API, b.API), strings.Compare(a.Name, b.Name))
	})
	slices.SortFunc(problems, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return out, errors.Join(problems...)
}
