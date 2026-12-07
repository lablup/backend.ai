package main

import (
	"fmt"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// A name with the `admin` prefix is for an operation that takes other input than the scoped
// operation of the same entity (BEP-1086 operations): a search over every row, which has no
// scope. An operation that differs only by who may call it is one operation and the gate
// checks the permission, so the check rejects every other `admin` operation: a GraphQL
// mutation, a GraphQL query that is not a search, and a REST operationId that does not
// start with `adminSearch`.

const (
	adminPrefix      = "admin"
	adminSearchPfx   = "adminSearch"
	suffixPage       = "Page"
	suffixConnection = "Connection"
)

// hasAdminPrefix reports whether a name is `admin` followed by an upper case letter, so
// `administrators` is not an admin operation.
func hasAdminPrefix(name string) bool {
	rest, ok := strings.CutPrefix(name, adminPrefix)
	return ok && rest != "" && rest[0] >= 'A' && rest[0] <= 'Z'
}

// adminGQLProblems reports the root fields of the document with the `admin` prefix that
// are not a search: a mutation, or a query whose result is not a `<X>Page` or
// `<X>Connection`.
func adminGQLProblems(doc *ast.SchemaDocument) []string {
	roots := gqlRoots(doc)
	query := gqlRootNames()["query"]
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
					(strings.HasSuffix(res, suffixPage) || strings.HasSuffix(res, suffixConnection))
				if !search {
					out = append(out, fmt.Sprintf("graphql: %s.%s: the `admin` prefix is only for a search; an operation that differs from the scoped one only by who may call it is one operation without the prefix", d.Name, f.Name))
				}
			}
		}
	}
	return out
}

// adminRESTProblems reports the operations of the paths whose operationId has the `admin`
// prefix and does not start with `adminSearch`.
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
			if hasAdminPrefix(id) && !strings.HasPrefix(id, adminSearchPfx) {
				out = append(out, fmt.Sprintf("openapi: %s %s: operationId %s has the `admin` prefix, which is only for a search (adminSearch<X>); an operation that differs from the scoped one only by who may call it is one operation without the prefix", strings.ToUpper(m), path, id))
			}
		}
	}
	return out
}
