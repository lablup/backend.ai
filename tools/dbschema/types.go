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

// override is one `column:` override of sqlc.yaml.
type override struct {
	Column string `yaml:"column"` // table.column
	GoType goType `yaml:"go_type"`
}

type sqlcFile struct {
	Overrides struct {
		Go struct {
			Overrides []yaml.Node `yaml:"overrides"`
		} `yaml:"go"`
	} `yaml:"overrides"`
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

// readTypedColumns reads the `column:` overrides with a struct go_type of a sqlc.yaml: the
// top-level ones and those of every entry. An override by db_type, or with a string go_type,
// is not one of them. A file that gives none is an error: the types would be lost unnoticed.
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
	if err := out.add(f.Overrides.Go.Overrides); err != nil {
		return nil, err
	}
	for _, entry := range f.SQL {
		if err := out.add(entry.Gen.Go.Overrides); err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("sqlc.yaml has no `column:` override")
	}
	return out, nil
}

// add takes the `column:` overrides of one list of overrides.
func (c typedColumns) add(nodes []yaml.Node) error {
	for i := range nodes {
		var o override
		if err := nodes[i].Decode(&o); err != nil {
			continue // go_type is a string: a db_type override
		}
		if o.Column == "" {
			continue
		}
		if strings.Count(o.Column, ".") != 1 || o.GoType.Import == "" || o.GoType.Type == "" {
			return fmt.Errorf("sqlc.yaml override of %q needs table.column and a go_type with import and type", o.Column)
		}
		prev, seen := c[o.Column]
		if seen && prev != o.GoType {
			return fmt.Errorf("sqlc.yaml gives %s two different types", o.Column)
		}
		c[o.Column] = o.GoType
	}
	return nil
}
