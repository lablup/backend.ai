package recipe

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

func graphqlSchema(t *testing.T) *ast.Schema {
	t.Helper()
	files, err := filepath.Glob("../../../api/graphql/*.graphqls")
	if err != nil || len(files) == 0 {
		t.Fatalf("no schema files: %v", err)
	}
	var sources []*ast.Source
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		sources = append(sources, &ast.Source{Name: f, Input: string(raw)})
	}
	schema, err := gqlparser.LoadSchema(sources...)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// jsonFields returns the types of the fields of a settings struct by their JSON name.
func jsonFields(typ reflect.Type) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	for f := range typ.Fields() {
		if f.Anonymous {
			maps.Copy(out, jsonFields(f.Type))
			continue
		}
		// A recipe rejects a field only a request of Merge writes.
		if f.Tag.Get("recipe") == "request" {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		out[name] = f.Type
	}
	return out
}

type coverage struct {
	t      *testing.T
	schema *ast.Schema
	rules  map[string]inputRule
}

// check reports a field of the input that is not exactly one of taken and rejected.
func (c coverage) check(input string, typ reflect.Type) {
	def := c.schema.Types[input]
	if def == nil {
		c.t.Fatalf("the schema has no input %s", input)
	}
	taken, rule := jsonFields(typ), c.rules[input]
	for _, f := range def.Fields {
		goType, ok := taken[f.Name]
		_, rejected := rule.rejected[f.Name]
		if ok == rejected {
			c.t.Errorf("%s.%s: taken = %v, rejected = %v, want one of them", input, f.Name, ok, rejected)
		}
		delete(taken, f.Name)
		child := f.Type.Name()
		if !ok || c.schema.Types[child].Kind != ast.InputObject {
			continue
		}
		if _, ruled := c.rules[child]; ruled && rule.children[f.Name] != child {
			c.t.Errorf("%s.%s: the rule of %s is not reached", input, f.Name, child)
		}
		for goType.Kind() == reflect.Pointer || goType.Kind() == reflect.Slice {
			goType = goType.Elem()
		}
		c.check(child, goType)
	}
	for name := range taken {
		// A recipe keeps the port of the route until it takes the list of ingress frontends
		// (BAI-3426); no create input has it.
		if name == "routePort" && def.Name != "CreateSessionInput" {
			continue
		}
		c.t.Errorf("%s.%s is no field of the schema", input, name)
	}
}

func TestEveryCreateInputFieldIsTakenOrRejected(t *testing.T) {
	c := coverage{t: t, schema: graphqlSchema(t), rules: inputRules()}
	c.check("CreateSessionInput", reflect.TypeFor[SessionSettings]())
	c.check("CreateDeploymentInput", reflect.TypeFor[DeploymentSettings]())
	c.check("CreateModelDeploymentInput", reflect.TypeFor[ModelDeploymentSettings]())
}
