package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ettle/strcase"
)

// ownPathField is a field without arguments of a GraphQL object, a list under a parent, that its
// own REST path answers instead of the REST schema of the parent.
type ownPathField struct {
	Type  string
	Field string
	// Path is the REST path whose GET answers an object with the list in the property of Field, in
	// snake case.
	Path string
}

// ownPathFields lists those fields.
func ownPathFields() []ownPathField {
	return []ownPathField{
		{Type: "Kernel", Field: "devices", Path: "/v2/kernels/{kernel_id}/devices"},
		{Type: "RecipeRevision", Field: "configurations", Path: "/v2/recipe-revisions/{recipe_revision_id}/configurations"},
		{Type: "RecipeRevision", Field: "deviceSupports", Path: "/v2/recipe-revisions/{recipe_revision_id}/device-supports"},
	}
}

// ownPathProblems checks each listed field against its path and takes it out of gql, so the pair
// check does not ask for it in the REST schema of the parent. An entry whose field or path is gone,
// or whose path does not answer a list of the same type, is a problem.
func ownPathProblems(gql, rest map[string]*shapeType, paths object, fields []ownPathField) []string {
	var out []string
	for _, f := range fields {
		if gql[f.Type] == nil && rest[f.Type] == nil {
			// The sources under this root do not declare the parent at all.
			continue
		}
		where := fmt.Sprintf("%s.%s (answered by GET %s)", f.Type, f.Field, f.Path)
		named := func(s shape) bool { return s.Name == f.Field }
		t := gql[f.Type]
		at := -1
		if t != nil {
			at = slices.IndexFunc(t.Fields, named)
		}
		if at < 0 || !strings.HasPrefix(t.Fields[at].Type, "[") {
			out = append(out, where+": GraphQL has no such list field")
			continue
		}
		want := t.Fields[at].Type
		t.Fields = slices.Delete(t.Fields, at, at+1)
		node := paths
		for _, key := range []string{f.Path, "get", "responses", "200", "content", "application/json", "schema"} {
			node, _ = node[key].(object)
		}
		answer := rest[refName(node)]
		if answer == nil {
			out = append(out, where+": OpenAPI has no such path with an object answer")
			continue
		}
		property := strcase.ToSnake(f.Field)
		i := slices.IndexFunc(answer.Fields, func(s shape) bool { return s.Name == property })
		if i < 0 || answer.Fields[i].Type != want {
			out = append(out, fmt.Sprintf("%s: %s has no property %s of %s", where, refName(node), property, want))
		}
	}
	return out
}
