package main

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// The `admin` prefix marks the form without a scope of an operation that takes a scope
// (BEP-1086 operations): a search over every row, the create of an entity no scope owns,
// an aggregate, the form of an operation that has a scoped or a plain sibling (`adminMetricPresetResult`
// beside `scopedMetricPresetResult`), the run of a value that is not stored (`Preview`), and
// the enable or disable of a global state by name. An operation that names its target by
// `id`, `ids` or `items` (get, update, delete, restore, purge and their bulk forms) differs
// from the scoped one only by who may call it, so it is one operation and the gate checks
// the permission. The check rejects any other `admin` operation.

const (
	adminPrefix      = "admin"
	adminSearchPfx   = "adminSearch"
	adminCreatePfx   = "adminCreate"
	adminAggregatePf = "adminAggregate"
	adminPreviewPfx  = "adminPreview"
	adminEnablePfx   = "adminEnable"
	adminDisablePfx  = "adminDisable"
	suffixPreview    = "Preview"
	suffixPage       = "Page"
	suffixConnection = "Connection"
	suffixAggregate  = "Aggregate"
)

// byIDVerbs start the name of an operation that names its target by id (get, update, delete,
// restore, purge and the bulk forms). Such an operation never takes the prefix, even when a
// sibling exists.
func byIDVerbs() []string {
	return []string{"adminGet", "adminUpdate", "adminDelete", "adminRestore", "adminPurge", "adminPartialBulk", "adminBulk"}
}

func byID(name string) bool {
	for _, v := range byIDVerbs() {
		if strings.HasPrefix(name, v) {
			return true
		}
	}
	return false
}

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
	siblings := map[string]bool{}
	for _, list := range []ast.DefinitionList{doc.Definitions, doc.Extensions} {
		for _, d := range list {
			if roots[d.Name] {
				for _, f := range d.Fields {
					siblings[d.Name+"."+f.Name] = true
				}
			}
		}
	}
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
				rest := strings.TrimPrefix(f.Name, adminPrefix)
				// A scoped sibling makes the admin form of the same operation. A plain sibling does
				// too, unless the field names its target by id: that is a get.
				byIDArg := false
				for _, a := range f.Arguments {
					byIDArg = byIDArg || a.Name == "id" || a.Name == "ids"
				}
				hasSibling := !byID(f.Name) &&
					(siblings[d.Name+".scoped"+rest] || !byIDArg && siblings[d.Name+"."+strings.ToLower(rest[:1])+rest[1:]])
				byName := !byIDArg
				search := d.Name == query &&
					(strings.HasSuffix(res, suffixPage) || strings.HasSuffix(res, suffixConnection) || strings.HasSuffix(res, suffixAggregate) ||
						hasSibling || byName && strings.HasSuffix(f.Name, suffixPreview))
				write := d.Name == mutation &&
					(strings.HasPrefix(f.Name, adminCreatePfx) || byName && (strings.HasPrefix(f.Name, adminEnablePfx) || strings.HasPrefix(f.Name, adminDisablePfx)))
				if !search && !write {
					out = append(out, fmt.Sprintf("graphql: %s.%s: the `admin` prefix is for a search, an aggregate, a create, the form of an operation that has a scoped or plain sibling, a preview and an enable or disable by name; an operation that names its target by id differs from the scoped one only by who may call it, so it takes no prefix", d.Name, f.Name))
				}
			}
		}
	}
	return out
}

// pathIDParam matches a path parameter that is an id (`{id}`, `{vfolder_id}`); `{name}` is not.
const pathIDParam = `\{(\w*_)?ids?\}`

// adminRESTProblems reports the operations of the paths whose operationId has the `admin`
// prefix that no rule of the header comment allows.
func adminRESTProblems(paths object) []string {
	var out []string
	ids := map[string]bool{}
	for _, path := range sortedKeys(paths) {
		item, _ := paths[path].(object)
		for _, m := range sortedKeys(item) {
			if operation, _ := item[m].(object); isMethod(m) {
				id, _ := operation["operationId"].(string)
				ids[id] = true
			}
		}
	}
	for _, path := range sortedKeys(paths) {
		item, _ := paths[path].(object)
		for _, m := range sortedKeys(item) {
			if !isMethod(m) {
				continue
			}
			operation, _ := item[m].(object)
			id, _ := operation["operationId"].(string)
			if !hasAdminPrefix(id) {
				continue
			}
			rest := strings.TrimPrefix(id, adminPrefix)
			// An operation whose path holds an id names its target by id: only a scoped sibling
			// makes its admin form.
			hasID := regexp.MustCompile(pathIDParam).MatchString(path)
			sibling := !byID(id) && (ids["scoped"+rest] || !hasID && ids[strings.ToLower(rest[:1])+rest[1:]])
			allowed := sibling
			for _, pfx := range []string{adminSearchPfx, adminAggregatePf, adminCreatePfx} {
				allowed = allowed || strings.HasPrefix(id, pfx)
			}
			for _, pfx := range []string{adminPreviewPfx, adminEnablePfx, adminDisablePfx} {
				allowed = allowed || !hasID && strings.HasPrefix(id, pfx)
			}
			if !allowed {
				out = append(out, fmt.Sprintf("openapi: %s %s: operationId %s has the `admin` prefix, which is for a search (adminSearch<X>), an aggregate (adminAggregate<X>), a create (adminCreate<X>), a preview, an enable or disable by name, and the form of an operation that has a scoped or plain sibling; an operation that names its target by id takes no prefix", strings.ToUpper(m), path, id))
			}
		}
	}
	return out
}
