package main

import (
	"fmt"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// The `admin` prefix marks the form without a scope of an operation that takes a scope
// (BEP-1086 operations): a search over every row, and the create of an entity no scope
// owns, and an aggregate. An operation that names its target by `id`, `ids` or `items` (get, update, delete,
// restore, purge and their bulk forms) differs from the scoped one only by who may call it,
// so it is one operation and the gate checks the permission. The check rejects an `admin`
// operation that is neither a search nor a create: a GraphQL query that is not a
// `<X>Page` or `<X>Connection` (a search) or a `<X>Aggregate` (an aggregate), a GraphQL
// mutation whose name does not start with `adminCreate`, and a REST operationId that starts
// with none of `adminSearch`, `adminAggregate` and `adminCreate`.

const (
	adminPrefix      = "admin"
	adminSearchPfx   = "adminSearch"
	adminCreatePfx   = "adminCreate"
	adminAggregatePf = "adminAggregate"
	suffixPage       = "Page"
	suffixConnection = "Connection"
	suffixAggregate  = "Aggregate"
)

// hasAdminPrefix reports whether a name is `admin` followed by an upper case letter, so
// `administrators` is not an admin operation.
func hasAdminPrefix(name string) bool {
	rest, ok := strings.CutPrefix(name, adminPrefix)
	return ok && rest != "" && rest[0] >= 'A' && rest[0] <= 'Z'
}

// adminGQLProblems reports the root fields of the document with the `admin` prefix that
// are neither a search (a query whose result is a `<X>Page` or `<X>Connection`) nor a
// create (a mutation named `adminCreate<X>`).
func adminGQLProblems(doc *ast.SchemaDocument) []string {
	roots := gqlRoots(doc)
	query, mutation := gqlRootNames()["query"], gqlRootNames()["mutation"]
	var out []string
	for _, list := range []ast.DefinitionList{doc.Definitions, doc.Extensions} {
		for _, d := range list {
			if !roots[d.Name] {
				continue
			}
			for _, f := range d.Fields {
				if !hasAdminPrefix(f.Name) {
					continue
				}
				res := f.Type.NamedType
				search := d.Name == query &&
					(strings.HasSuffix(res, suffixPage) || strings.HasSuffix(res, suffixConnection) || strings.HasSuffix(res, suffixAggregate))
				create := d.Name == mutation && strings.HasPrefix(f.Name, adminCreatePfx)
				if !search && !create {
					out = append(out, fmt.Sprintf("graphql: %s.%s: the `admin` prefix is only for a search, an aggregate and a create; an operation that names its target by id differs from the scoped one only by who may call it, so it takes no prefix", d.Name, f.Name))
				}
			}
		}
	}
	return out
}

// adminRESTProblems reports the operations of the paths whose operationId has the `admin`
// prefix and starts with neither `adminSearch` nor `adminCreate`.
func adminRESTProblems(paths object) []string {
	var out []string
	for _, path := range sortedKeys(paths) {
		item, _ := paths[path].(object)
		for _, m := range sortedKeys(item) {
			if !isMethod(m) {
				continue
			}
			operation, _ := item[m].(object)
			id, _ := operation["operationId"].(string)
			if hasAdminPrefix(id) && !strings.HasPrefix(id, adminSearchPfx) && !strings.HasPrefix(id, adminAggregatePf) && !strings.HasPrefix(id, adminCreatePfx) {
				out = append(out, fmt.Sprintf("openapi: %s %s: operationId %s has the `admin` prefix, which is only for a search (adminSearch<X>), an aggregate (adminAggregate<X>) and a create (adminCreate<X>); an operation that names its target by id takes no prefix", strings.ToUpper(m), path, id))
			}
		}
	}
	return out
}
