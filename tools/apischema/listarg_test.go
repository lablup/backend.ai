package main

import (
	"strings"
	"testing"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

func listArgDoc(t *testing.T, arg string) *ast.SchemaDocument {
	t.Helper()
	src := goTagDirective + "input Item { a: String }\ntype Query { things(" + arg + "): String }\n"
	doc, err := loadDoc(t, src)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func loadDoc(t *testing.T, src string) (*ast.SchemaDocument, error) {
	t.Helper()
	s, err := gqlparser.LoadSchema(&ast.Source{Name: "t.graphqls", Input: strings.Replace(src, "on INPUT_FIELD_DEFINITION | FIELD_DEFINITION", "on INPUT_FIELD_DEFINITION | FIELD_DEFINITION | ARGUMENT_DEFINITION", 1)})
	if err != nil {
		return nil, err
	}
	doc := &ast.SchemaDocument{}
	for _, d := range s.Types {
		doc.Definitions = append(doc.Definitions, d)
	}
	return doc, nil
}

func TestListArgumentNeedsMinAndTheRESTBounds(t *testing.T) {
	rest := object{"components": object{"schemas": object{"Body": object{"properties": object{"items": object{
		"type": "array", "items": object{"$ref": schemaRefPfx + "Item"}, "minItems": 1, "maxItems": 100,
	}}}}}}
	cases := []struct{ name, arg, want string }{
		{"no tag", `items: [Item!]!`, "needs `min`"},
		{"empty allowed", `items: [Item!]! @goTag(key: "validate", value: "max=100")`, "needs `min`"},
		{"no max", `items: [Item!]! @goTag(key: "validate", value: "min=1")`, "maxItems 100 has no max"},
		{"other max", `items: [Item!]! @goTag(key: "validate", value: "min=1,max=50")`, "differs from max=50"},
		{"same", `items: [Item!]! @goTag(key: "validate", value: "min=1,max=100")`, ""},
	}
	for _, c := range cases {
		got := strings.Join(listArgProblems(listArgDoc(t, c.arg), rest), "\n")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
