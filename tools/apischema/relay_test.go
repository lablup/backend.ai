package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

func TestRelaySchemaReplacedImplements(t *testing.T) {
	const legacy = `interface Part {
  id: ID!
}

interface Shelf {
  rows: [Part]!
}

type Widget implements Part {
  id: ID!
}

type Gadget {
  id: ID!
}

type WidgetShelf implements Shelf {
  rows: [Widget]!
}

type Query {
  widgets: WidgetShelf
}
`
	const replaced = "type Widget {\n  id: ID!\n}\n"
	tests := []struct {
		name     string
		graphene string
		newGQL   string
		want     string // the validation error, empty when the schema is valid
	}{
		{
			name:     "a replaced type drops the implements",
			graphene: legacy,
			newGQL:   replaced,
		},
		{
			name:     "a type that never matched fails",
			graphene: legacy + "\ntype GadgetShelf implements Shelf {\n  rows: [Gadget]!\n}\n",
			newGQL:   replaced,
			want:     "For GadgetShelf to implement Shelf the field rows must have type [Part]!",
		},
		{
			name:     "a missing field fails",
			graphene: legacy + "\ninterface Sized {\n  size: Int\n  rows: [Part]!\n}\n\ntype SizedShelf implements Sized {\n  rows: [Widget]!\n}\n",
			newGQL:   replaced,
			want:     "For SizedShelf to implement Sized it must have a field called size.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, gqlGrapheneSchema)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tt.graphene), 0o644); err != nil {
				t.Fatal(err)
			}
			writeNewGQL(t, root, "widget.graphqls", tt.newGQL)
			doc, err := composeRelay(root)
			if err != nil {
				t.Fatal(err)
			}
			got := formatGQL(doc)
			_, err = gqlparser.LoadSchema(&ast.Source{Name: "relay.graphqls", Input: got})
			if tt.want != "" {
				if err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Fatalf("error = %v, want %q", err, tt.want)
				}
				return
			}
			if err != nil {
				t.Fatalf("%v\n%s", err, got)
			}
			if strings.Contains(got, "WidgetShelf implements") {
				t.Errorf("WidgetShelf keeps the interface:\n%s", got)
			}
		})
	}
}
