package permission_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func TestMetricTypesAllowReadOnly(t *testing.T) {
	for _, typ := range []string{permission.SessionMetric, permission.AgentMetric} {
		for _, b := range permission.Bits() {
			if got, want := permission.Allowed(typ, b), b == rbac.PermissionRead; got != want {
				t.Errorf("Allowed(%s, %d) = %v, want %v", typ, b, got, want)
			}
		}
	}
}

func TestEveryOperationOfAnEntityTypeIsAllowed(t *testing.T) {
	types := permission.EntityTypes()
	if len(types) == 0 || !slices.IsSorted(types) {
		t.Fatalf("entity types = %v", types)
	}
	for _, b := range permission.Bits() {
		if !permission.Allowed(types[0], b) {
			t.Errorf("Allowed(%s, %d) = false", types[0], b)
		}
	}
	if permission.Allowed("no-such-type", rbac.PermissionRead) || permission.Known("no-such-type") {
		t.Error("an unknown entity type is allowed")
	}
}

func TestValidateItemRefusesWhatTheMatrixDoesNot(t *testing.T) {
	if err := permission.ValidateItem(errcode.Create, permission.Item{EntityType: permission.SessionMetric, Bit: rbac.PermissionUpdate}); err == nil {
		t.Error("UPDATE of a metric type passed")
	}
	if err := permission.ValidateItem(errcode.Create, permission.Item{EntityType: permission.SessionMetric, Bit: rbac.PermissionRead}); err != nil {
		t.Errorf("READ of a metric type: %v", err)
	}
}

// declared is what the entity package declares: the type of each entity kind, the type of each
// field kind and the field kinds marked dangling, read from the source.
type declared struct {
	entities []string
	fields   map[string]string // receiver name to field type
	dangling []string          // field types
}

func readDeclared(t *testing.T) declared {
	t.Helper()
	dir := filepath.Join("..", "entity")
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("entity sources: %v, %v", files, err)
	}
	d := declared{fields: map[string]string{}}
	var dangling []string
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || len(fn.Recv.List) != 1 {
				continue
			}
			recv, ok := fn.Recv.List[0].Type.(*ast.Ident)
			if !ok {
				continue
			}
			switch fn.Name.Name {
			case "Type":
				d.entities = append(d.entities, returned(t, fn))
			case "FieldType":
				d.fields[recv.Name] = returned(t, fn)
			case "Dangling":
				dangling = append(dangling, recv.Name)
			}
		}
	}
	for _, r := range dangling {
		d.dangling = append(d.dangling, d.fields[r])
	}
	sort.Strings(d.entities)
	sort.Strings(d.dangling)
	return d
}

// returned is the string literal a Type or FieldType method returns.
func returned(t *testing.T, fn *ast.FuncDecl) string {
	t.Helper()
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		t.Fatalf("%s does not return one value", fn.Name.Name)
	}
	lit, ok := ret.Results[0].(*ast.BasicLit)
	if !ok {
		t.Fatalf("%s does not return a string literal", fn.Name.Name)
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEntityTypesAreTheDeclaredEntityKinds(t *testing.T) {
	d := readDeclared(t)
	// storage_backend_type is declared and no permission names it.
	want := slices.DeleteFunc(slices.Clone(d.entities), func(s string) bool { return s == "storage_backend_type" })
	if got := permission.EntityTypes(); !slices.Equal(got, want) {
		t.Errorf("entity types differ from the declared kinds\n got  %v\n want %v", got, want)
	}
}

func TestPermissionTypesAreEntityKindsDanglingFieldsAndPermissionOnlyTypes(t *testing.T) {
	d := readDeclared(t)
	if len(d.dangling) == 0 {
		t.Fatal("no dangling field is declared")
	}
	// The metric types are the permission types that are neither an entity kind nor a field.
	want := slices.Concat(permission.EntityTypes(), d.dangling, []string{permission.SessionMetric, permission.AgentMetric})
	sort.Strings(want)
	if got := permission.PermissionTypes(); !slices.Equal(got, want) {
		t.Errorf("permission types\n got  %v\n want %v", got, want)
	}
}

func TestOwnedFieldsAndEntityExtensionHaveNoPermissionType(t *testing.T) {
	for _, typ := range []string{"error_log", "entity_label", "kernel_group", "entity_extension"} {
		if permission.Known(typ) {
			t.Errorf("%s is a permission type", typ)
		}
		if slices.Contains(permission.EntityTypes(), typ) {
			t.Errorf("%s is an entity type", typ)
		}
	}
}

func TestDanglingFieldsAllowReadOnly(t *testing.T) {
	for _, typ := range readDeclared(t).dangling {
		for _, b := range permission.Bits() {
			if got, want := permission.Allowed(typ, b), b == rbac.PermissionRead; got != want {
				t.Errorf("Allowed(%s, %d) = %v, want %v", typ, b, got, want)
			}
		}
		if slices.Contains(permission.EntityTypes(), typ) {
			t.Errorf("%s is an entity type", typ)
		}
	}
}
