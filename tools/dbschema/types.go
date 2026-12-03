package main

import (
	"fmt"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"
)

// goType is the Go type sqlc.yaml gives to a column.
type goType struct {
	Import  string `yaml:"import"`
	Type    string `yaml:"type"`
	Pointer bool   `yaml:"pointer"`
}

// override is one `column:` override of a sqlc.yaml entry.
type override struct {
	Column string `yaml:"column"` // table.column
	GoType goType `yaml:"go_type"`
}

type sqlcFile struct {
	SQL []struct {
		Gen struct {
			Go struct {
				Overrides []yaml.Node `yaml:"overrides"`
			} `yaml:"go"`
		} `yaml:"gen"`
	} `yaml:"sql"`
}

// typedColumns maps "table.column" to the type sqlc.yaml gives the column.
type typedColumns map[string]goType

// readTypedColumns reads the `column:` overrides of every entry of a sqlc.yaml with a
// struct go_type. An override by db_type, or with a string go_type, is not one of them.
func readTypedColumns(path string) (typedColumns, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseTypedColumns(src)
}

func parseTypedColumns(src []byte) (typedColumns, error) {
	var f sqlcFile
	if err := yaml.Unmarshal(src, &f); err != nil {
		return nil, fmt.Errorf("read sqlc.yaml: %w", err)
	}
	out := typedColumns{}
	for _, entry := range f.SQL {
		for i := range entry.Gen.Go.Overrides {
			node := &entry.Gen.Go.Overrides[i]
			var o override
			if err := node.Decode(&o); err != nil {
				continue // go_type is a string: a db_type override
			}
			if o.Column == "" {
				continue
			}
			if strings.Count(o.Column, ".") != 1 || o.GoType.Import == "" || o.GoType.Type == "" {
				return nil, fmt.Errorf("sqlc.yaml override of %q needs table.column and a go_type with import and type", o.Column)
			}
			prev, seen := out[o.Column]
			if seen && prev != o.GoType {
				return nil, fmt.Errorf("sqlc.yaml gives %s two different types", o.Column)
			}
			out[o.Column] = o.GoType
		}
	}
	return out, nil
}
