package permission_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func TestEveryOperationOfAnEntityTypeIsAllowed(t *testing.T) {
	types := permission.EntityTypes()
	if len(types) == 0 || !slices.IsSorted(types) {
		t.Fatalf("entity types = %v", types)
	}
	for _, typ := range types {
		uses := typ == "session" || typ == "deployment"
		for _, b := range permission.Bits() {
			if want := b != rbac.PermissionUse || uses; permission.Allowed(typ, b) != want {
				t.Errorf("Allowed(%s, %d) = %t", typ, b, !want)
			}
		}
		err := permission.ValidateItem(errcode.Create, permission.Item{EntityType: typ, Bit: rbac.PermissionUse})
		if k, _ := errcode.KindOf(err); (err == nil) != uses || (!uses && k != errcode.InvalidInput) {
			t.Errorf("ValidateItem(%s, USE) = %v", typ, err)
		}
	}
	if permission.Allowed("no-such-type", rbac.PermissionRead) || permission.Known("no-such-type") {
		t.Error("an unknown entity type is allowed")
	}
}

func TestTheDanglingFieldsAndMetricsAreNoPermissionType(t *testing.T) {
	for _, typ := range []string{"audit_log", "transition_history", "session_metric", "agent_metric"} {
		if permission.Known(typ) {
			t.Errorf("%s is a permission type", typ)
		}
		for _, b := range permission.Bits() {
			err := permission.ValidateItem(errcode.Create, permission.Item{EntityType: typ, Bit: b})
			if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
				t.Errorf("ValidateItem(%s, %d) = %v, want InvalidInput", typ, b, err)
			}
		}
	}
}

// declared is what the entity package declares: the type of each entity kind, the type of each
// field kind and the field kinds marked dangling, read from the source.
type declared struct {
	entities []string
	fields   map[string]string // directory and receiver name to field type
	dangling []string          // field types
}

func readDeclared(t *testing.T) declared {
	t.Helper()
	// The kinds are declared in the package entity and in the packages under it
	// (internal/domain/AGENTS.md), so the scan covers every directory below it.
	var files []string
	err := filepath.WalkDir(filepath.Join("..", "entity"), func(path string, de fs.DirEntry, err error) error {
		if err == nil && !de.IsDir() && strings.HasSuffix(path, ".go") {
			files = append(files, path)
		}
		return err
	})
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
			if fn.Name.Name != "Type" && fn.Name.Name != "FieldType" && fn.Name.Name != "Dangling" {
				continue
			}
			recv, ok := fn.Recv.List[0].Type.(*ast.Ident)
			if !ok {
				// The generic ID[K] has a Type and a FieldType method; nothing else may
				// have a pointer receiver.
				if _, generic := fn.Recv.List[0].Type.(*ast.IndexExpr); generic {
					continue
				}
				t.Fatalf("%s: %s has a receiver that is not a plain kind type", fset.Position(fn.Pos()), fn.Name.Name)
			}
			if !strings.HasSuffix(recv.Name, "Kind") {
				continue
			}
			switch fn.Name.Name {
			case "Type":
				d.entities = append(d.entities, returned(t, fset, fn))
			case "FieldType":
				d.fields[filepath.Dir(f)+"."+recv.Name] = returned(t, fset, fn)
			case "Dangling":
				dangling = append(dangling, filepath.Dir(f)+"."+recv.Name)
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
func returned(t *testing.T, fset *token.FileSet, fn *ast.FuncDecl) string {
	t.Helper()
	where := fset.Position(fn.Pos())
	if fn.Body == nil || len(fn.Body.List) != 1 {
		t.Fatalf("%s: %s does not have a single return statement", where, fn.Name.Name)
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		t.Fatalf("%s: %s does not return one value", where, fn.Name.Name)
	}
	lit, ok := ret.Results[0].(*ast.BasicLit)
	if !ok {
		t.Fatalf("%s: %s does not return a string literal", where, fn.Name.Name)
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEntityTypesAreTheDeclaredEntityKinds(t *testing.T) {
	d := readDeclared(t)
	// These kinds are declared and no permission names them.
	unnamed := []string{
		string(entity.StorageBackendTypeKind{}.Type()), string(datasource.Kind{}.Type()),
		string(entity.MetricPresetKind{}.Type()), string(entity.MetricPresetCategoryKind{}.Type()),
	}
	want := slices.DeleteFunc(slices.Clone(d.entities), func(s string) bool { return slices.Contains(unnamed, s) })
	if got := permission.EntityTypes(); !slices.Equal(got, want) {
		t.Errorf("entity types differ from the declared kinds\n got  %v\n want %v", got, want)
	}
	if got := permission.DeclaredEntityTypes(); !slices.Equal(got, d.entities) {
		t.Errorf("declared entity types\n got  %v\n want %v", got, d.entities)
	}
}

func TestPermissionTypesAreEntityKindsAndScopeAdmin(t *testing.T) {
	want := append(permission.EntityTypes(), permission.ScopeAdmin)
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

func TestDanglingFieldsHaveNoPermissionType(t *testing.T) {
	d := readDeclared(t)
	if len(d.dangling) == 0 {
		t.Fatal("no dangling field is declared")
	}
	for _, typ := range d.dangling {
		if permission.Known(typ) {
			t.Errorf("%s is a permission type", typ)
		}
	}
}

func TestScopeAdminIsAnUpdateOnlyTypeOfADomainAndAProject(t *testing.T) {
	if !slices.Contains(permission.PermissionTypes(), permission.ScopeAdmin) || slices.Contains(permission.EntityTypes(), permission.ScopeAdmin) {
		t.Fatal("scope_admin is not a permission type or is an entity type")
	}
	for _, b := range permission.Bits() {
		if got, want := permission.Allowed(permission.ScopeAdmin, b), b == rbac.PermissionUpdate; got != want {
			t.Errorf("Allowed(scope_admin, %d) = %v, want %v", b, got, want)
		}
	}
	for _, c := range []struct {
		scope entity.Type
		want  bool
	}{
		{entity.DomainKind{}.Type(), true},
		{entity.ProjectKind{}.Type(), true},
		{entity.UserKind{}.Type(), false},
		{entity.Type("global"), false},
	} {
		if got := permission.AllowedIn(c.scope, permission.ScopeAdmin); got != c.want {
			t.Errorf("AllowedIn(%s, scope_admin) = %v, want %v", c.scope, got, c.want)
		}
		if !permission.AllowedIn(c.scope, "session") {
			t.Errorf("AllowedIn(%s, session) = false", c.scope)
		}
	}
}

func TestCheckScopeRejectsScopeAdminOutsideADomainAndAProject(t *testing.T) {
	items := []permission.Item{{EntityType: "session", Bit: rbac.PermissionRead}, {EntityType: permission.ScopeAdmin, Bit: rbac.PermissionUpdate}}
	if err := permission.CheckScope(errcode.Create, entity.DomainKind{}.Type(), items); err != nil {
		t.Errorf("domain: %v", err)
	}
	if err := permission.CheckScope(errcode.Create, entity.UserKind{}.Type(), items); err == nil {
		t.Error("a user scope role took scope_admin")
	}
	if err := permission.CheckScope(errcode.Update, entity.Type("global"), items); err == nil {
		t.Error("a global scope role took scope_admin")
	}
}

func TestARoleTakesTheReadOfARecipe(t *testing.T) {
	item := permission.Item{EntityType: "recipe", Bit: rbac.PermissionRead}
	if err := permission.ValidateItem(errcode.Create, item); err != nil {
		t.Errorf("ValidateItem(recipe, read) = %v", err)
	}
}
