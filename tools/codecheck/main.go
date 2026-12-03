// Command codecheck fails when a Go file of the module breaks a code rule that
// golangci-lint cannot enforce without exceptions.
//
// Checks: blank imports (`import _ "pkg"`), `func init()`, package-level
// variables and `//go:embed`. A package-level variable is allowed only as an
// `Err` sentinel made with errors.New or fmt.Errorf, or as a `//go:embed`
// variable in the `migrations` directory. `//go:embed` is allowed only in the
// `migrations` directory. A release call (`Unlock`, `RUnlock`, `Close`, `Rollback`,
// `Release`, a cancel function) is allowed only inside a `defer`, and a `Lock`,
// `RLock` or cancel function must be followed directly by its deferred release.
// A goroutine (`go`, `Go`, `TryGo`) is allowed only in `internal/routine`; a test
// file is not checked for goroutines. A function, function literal, function type
// or interface method may return three or more values only as `(T, bool, error)`.
// A package of an entity does not import the package of another entity: the packages
// under `internal/store/postgres/service/`, under `internal/store/postgres/reconcile/`
// and under `internal/domain/` (the shared `entity`, `query`, `patch`, `errcode` and
// `rbac` excepted) are siblings.
// A name type of `internal/domain/entity` (a type with a `KeyName` method, `DomainName`) is
// made from a string only by its `Parse<Name>` function: `entity.DomainName(s)` of anything
// but a constant (a string literal or a `const`) is rejected, a conversion in
// `Parse<Name>` itself excepted.
// `errors.Is`, `errors.As` and `errcode.KindOf` are allowed only in the directories of
// `errorBoundaries` and in test files. `any` and `interface{}` (an interface with no method and
// no type set) are allowed in non-test code of `internal/` and `cmd/` only as a generic
// constraint (`[T any]`), as `Scan(any) error` (sql.Scanner) and in the directories of
// `anyBoundaries`. No file is exempt for the other checks,
// a main package and a test file included. Skipped: generated files
// (`// Code generated ... DO NOT EDIT.`), `testdata` directories and directories
// starting with `.` or `_`.
//
// Usage, from the repository root:
//
//	go run ./tools/codecheck [root]
//
// To add a check, append a function to `checks()`.
package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A check returns one finding per violation in the file.
// dir is the slash-separated directory of the file relative to the root.
type check func(file *ast.File, dir string) []finding

type finding struct {
	pos token.Pos
	msg string
}

// checks returns the checks of a file. A test file is not checked for goroutines
// and for error inspection.
func checks(test bool, names []string) []check {
	list := []check{blankImports, initFuncs, packageVars, embeds, releaseDefer, resultCount, siblingImports, nameConversions(names)}
	if !test {
		list = append(list, goroutines, errorInspection, anyUse)
	}
	return list
}

// routineDir is the only directory that may start goroutines in non-test code.
const routineDir = "internal/routine"

// errorBoundaries lists the directories (slash-separated, relative to the root, exact
// match) that may call errors.Is and errors.As in non-test code, and the trees
// (a directory and everything under it).
//
//   - internal/store/postgres: TranslateError turns driver errors into errcode errors.
//   - internal/api/rest/problem, internal/api/graphql/resolver, internal/api/middleware:
//     map an errcode error to a response (Authenticate answers 401 for an error without a kind).
//   - internal/domain/errcode: defines the error type and its Is, As helpers.
//   - internal/routine: cancellation handling.
//   - internal/dbtest: test support that probes the database.
//   - internal/manager/app, internal/worker/app: server shutdown and flag.ErrHelp at the process edge.
//   - tools: command line tools.
func errorBoundaries() (exact, trees []string) {
	return []string{
		"internal/store/postgres",
		"internal/api/rest/problem",
		"internal/api/middleware",
		"internal/api/graphql/resolver",
		"internal/domain/errcode",
		"internal/routine",
		"internal/dbtest",
		"internal/manager/app",
		"internal/worker/app",
	}, []string{"tools"}
}

// anyBoundaries lists the directories (slash-separated, relative to the root, exact match,
// no subdirectory) of non-test code that may use `any` where an external API requires it.
//
//   - internal/store/postgres/search: the arguments and the scan targets of pgx.
//   - internal/api/graphql/resolver: the extensions map of a gqlgen error and its recover function.
//   - internal/api/validate: validator takes the input as `any`, and the strict server middleware
//     of oapi-codegen and the field middleware of gqlgen pass the request and the arguments as `any`.
//
// No directory of `internal/domain`, `store/postgres/service/<entity>`,
// `store/postgres/reconcile/<entity>` or an entity api package is listed.
func anyBoundaries() []string {
	return []string{
		"internal/store/postgres/search",
		"internal/api/graphql/resolver",
		"internal/api/validate",
	}
}

// embedDir is the only directory that may use `//go:embed`.
const embedDir = "migrations"

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	found, err := find(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "codecheck:", err)
		os.Exit(2)
	}
	for _, f := range found {
		fmt.Fprintln(os.Stderr, f)
	}
	if len(found) > 0 {
		fmt.Fprintf(os.Stderr, "codecheck: %d violation(s)\n", len(found))
		os.Exit(1)
	}
}

// find returns "<file>:<line>: <message>" for every violation under root.
func find(root string) ([]string, error) {
	var found []string
	fset := token.NewFileSet()
	names, err := nameTypes(fset, filepath.Join(root, filepath.FromSlash(entityDir)))
	if err != nil {
		return nil, err
	}
	generated := regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		if isGenerated(file, generated) {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		dir := filepath.ToSlash(filepath.Dir(rel))
		for _, c := range checks(strings.HasSuffix(path, "_test.go"), names) {
			for _, f := range c(file, dir) {
				found = append(found, fmt.Sprintf("%s:%d: %s", filepath.ToSlash(rel), fset.Position(f.pos).Line, f.msg))
			}
		}
		return nil
	})
	return found, err
}

// isGenerated reports the generated-file comment, which sits before the package clause.
func isGenerated(file *ast.File, generated *regexp.Regexp) bool {
	for _, group := range file.Comments {
		if group.Pos() >= file.Package {
			break
		}
		for _, c := range group.List {
			if generated.MatchString(c.Text) {
				return true
			}
		}
	}
	return false
}

// modulePath is the import path prefix of the module.
const modulePath = "github.com/lablup/backend.ai/"

// siblingGroups lists the directories whose subdirectories are the packages of one
// entity each. sharedDomain lists the subdirectories of internal/domain every entity may import.
func siblingGroups() []string {
	return []string{"internal/store/postgres/service", "internal/store/postgres/reconcile", "internal/domain"}
}

func sharedDomain() []string {
	return []string{"entity", "query", "patch", "errcode", "rbac"}
}

// entityRef names the entity package a path is in: the group directory and the entity name.
type entityRef struct{ group, name string }

// entityOf returns the entity of a slash-separated directory or import path relative to
// the root, or false when it is not inside a group.
func entityOf(p string) (entityRef, bool) {
	for _, g := range siblingGroups() {
		rest, found := strings.CutPrefix(p, g+"/")
		if !found {
			continue
		}
		name, _, _ := strings.Cut(rest, "/")
		if g == "internal/domain" && slices.Contains(sharedDomain(), name) {
			return entityRef{}, false
		}
		return entityRef{g, name}, name != ""
	}
	return entityRef{}, false
}

func siblingImports(file *ast.File, dir string) []finding {
	own, ok := entityOf(dir + "/x")
	if !ok {
		return nil
	}
	var out []finding
	for _, spec := range file.Imports {
		path := strings.Trim(spec.Path.Value, "\"`")
		rel, found := strings.CutPrefix(path, modulePath)
		if !found {
			continue
		}
		if other, isEntity := entityOf(rel); isEntity && other.group == own.group && other.name != own.name {
			out = append(out, finding{spec.Pos(), "import of the sibling entity package " + path})
		}
	}
	return out
}

func blankImports(file *ast.File, _ string) []finding {
	var out []finding
	for _, spec := range file.Imports {
		if spec.Name != nil && spec.Name.Name == "_" {
			out = append(out, finding{spec.Pos(), "blank import " + spec.Path.Value})
		}
	}
	return out
}

func initFuncs(file *ast.File, _ string) []finding {
	var out []finding
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "init" {
			out = append(out, finding{fn.Pos(), "func init"})
		}
	}
	return out
}

// packageVars reports every package-level var except an `Err` sentinel made
// with errors.New or fmt.Errorf and a `//go:embed` var in the embed directory.
func packageVars(file *ast.File, dir string) []finding {
	var out []finding
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			if isErrSentinel(vs) || dir == embedDir && (hasEmbed(gen.Doc) || hasEmbed(vs.Doc)) {
				continue
			}
			out = append(out, finding{vs.Pos(), "package variable " + names(vs)})
		}
	}
	return out
}

func names(vs *ast.ValueSpec) string {
	parts := make([]string, len(vs.Names))
	for i, n := range vs.Names {
		parts[i] = n.Name
	}
	return strings.Join(parts, ", ")
}

func isErrSentinel(vs *ast.ValueSpec) bool {
	if len(vs.Values) != len(vs.Names) {
		return false
	}
	for i, n := range vs.Names {
		if !strings.HasPrefix(n.Name, "Err") || !isErrorCtor(vs.Values[i]) {
			return false
		}
	}
	return true
}

func isErrorCtor(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return pkg.Name == "errors" && sel.Sel.Name == "New" || pkg.Name == "fmt" && sel.Sel.Name == "Errorf"
}

func hasEmbed(group *ast.CommentGroup) bool {
	if group == nil {
		return false
	}
	for _, c := range group.List {
		if isEmbedDirective(c.Text) {
			return true
		}
	}
	return false
}

func isEmbedDirective(text string) bool {
	return strings.HasPrefix(text, "//go:embed ") || strings.HasPrefix(text, "//go:embed\t")
}

// embeds reports every `//go:embed` directive outside the embed directory.
func embeds(file *ast.File, dir string) []finding {
	if dir == embedDir {
		return nil
	}
	var out []finding
	for _, group := range file.Comments {
		for _, c := range group.List {
			if isEmbedDirective(c.Text) {
				out = append(out, finding{c.Pos(), "go:embed outside " + embedDir})
			}
		}
	}
	return out
}

// isReleaseMethod reports the methods that release a resource.
func isReleaseMethod(name string) bool {
	switch name {
	case "Unlock", "RUnlock", "Close", "Rollback", "Release":
		return true
	}
	return false
}

// unlockOf maps a lock method to the method that releases it.
func unlockOf(lock string) string {
	switch lock {
	case "Lock":
		return "Unlock"
	case "RLock":
		return "RUnlock"
	}
	return ""
}

// methodCall returns the selector `x.M` of a call `x.M(...)`: X is the receiver
// expression and Sel the method name.
func methodCall(e ast.Expr) (*ast.SelectorExpr, bool) {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return sel, ok
}

// isCancelCtor reports a call of context.WithCancel, WithTimeout, WithDeadline or
// WithCancelCause.
func isCancelCtor(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "context" {
		return false
	}
	switch sel.Sel.Name {
	case "WithCancel", "WithTimeout", "WithDeadline", "WithCancelCause":
		return true
	}
	return false
}

// cancelVar returns the cancel function variable of `ctx, cancel := context.With...`.
func cancelVar(stmt ast.Stmt) (string, bool) {
	as, ok := stmt.(*ast.AssignStmt)
	if !ok || len(as.Lhs) != 2 || len(as.Rhs) != 1 || !isCancelCtor(as.Rhs[0]) {
		return "", false
	}
	id, ok := as.Lhs[1].(*ast.Ident)
	if !ok || id.Name == "_" {
		return "", false
	}
	return id.Name, true
}

// releaseDefer reports a release call outside a defer statement, a Lock or RLock
// that is not followed directly by the deferred matching unlock on the same
// receiver, and a cancel function that is not followed directly by `defer cancel()`.
// A release call (Unlock, RUnlock, Close, Rollback, Release, a cancel function) is
// allowed outside defer in a method named Close or Stop on a field of its receiver.
// A cancel function that the function returns or stores in a field is not deferred.
// A function literal passed to a Cleanup method (testing.T) counts as deferred.
func releaseDefer(file *ast.File, _ string) []finding {
	cancels := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if st, ok := n.(ast.Stmt); ok {
			if name, ok := cancelVar(st); ok {
				cancels[name] = true
			}
		}
		return true
	})

	var out []finding
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		owner := ownerName(fn)
		handedOut := handedOutNames(fn.Body)
		inDefer := 0
		var walk func(n ast.Node) bool
		walk = func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.DeferStmt:
				inDefer++
				ast.Inspect(n.Call, walk)
				inDefer--
				return false
			case *ast.BlockStmt:
				out = append(out, listFindings(n.List, handedOut)...)
			case *ast.CaseClause:
				out = append(out, listFindings(n.Body, handedOut)...)
			case *ast.CommClause:
				out = append(out, listFindings(n.Body, handedOut)...)
			case *ast.CallExpr:
				if sel, ok := methodCall(n); ok && sel.Sel.Name == "Cleanup" {
					for _, a := range n.Args {
						if _, isLit := a.(*ast.FuncLit); isLit {
							inDefer++
							ast.Inspect(a, walk)
							inDefer--
						} else {
							ast.Inspect(a, walk)
						}
					}
					ast.Inspect(n.Fun, walk)
					return false
				}
				if inDefer > 0 {
					break
				}
				if sel, ok := methodCall(n); ok && isReleaseMethod(sel.Sel.Name) && !isOwnerField(sel.X, owner) {
					out = append(out, finding{n.Pos(), sel.Sel.Name + " of " + types.ExprString(sel.X) + " outside defer"})
				}
				if id, ok := n.Fun.(*ast.Ident); ok && cancels[id.Name] {
					out = append(out, finding{n.Pos(), "cancel function " + id.Name + " called outside defer"})
				}
			}
			return true
		}
		ast.Inspect(fn.Body, walk)
	}
	return out
}

// ownerName returns the receiver name of a method named Close or Stop, else "".
func ownerName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) != 1 || len(fn.Recv.List[0].Names) != 1 {
		return ""
	}
	if n := fn.Name.Name; n != "Close" && n != "Stop" {
		return ""
	}
	return fn.Recv.List[0].Names[0].Name
}

// isOwnerField reports a receiver expression of the form `<owner>.field...`.
func isOwnerField(recv ast.Expr, owner string) bool {
	if owner == "" {
		return false
	}
	sel, ok := recv.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	for {
		switch x := sel.X.(type) {
		case *ast.Ident:
			return x.Name == owner
		case *ast.SelectorExpr:
			sel = x
		default:
			return false
		}
	}
}

// handedOutNames returns the identifiers a function returns, assigns to a field or
// puts in a composite literal.
func handedOutNames(body *ast.BlockStmt) map[string]bool {
	out := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ReturnStmt:
			for _, r := range n.Results {
				if id, ok := r.(*ast.Ident); ok {
					out[id.Name] = true
				}
			}
		case *ast.CompositeLit:
			for _, e := range n.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					e = kv.Value
				}
				if id, ok := e.(*ast.Ident); ok {
					out[id.Name] = true
				}
			}
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				if _, ok := l.(*ast.SelectorExpr); !ok || i >= len(n.Rhs) {
					continue
				}
				if id, ok := n.Rhs[i].(*ast.Ident); ok {
					out[id.Name] = true
				}
			}
		}
		return true
	})
	return out
}

// listFindings checks the Lock, RLock and cancel function statements of one
// statement list.
func listFindings(list []ast.Stmt, handedOut map[string]bool) []finding {
	var out []finding
	for i, stmt := range list {
		next := ast.Stmt(nil)
		if i+1 < len(list) {
			next = list[i+1]
		}
		if name, ok := cancelVar(stmt); ok {
			if !deferCalls(next, nil, name, "") && !handedOut[name] {
				out = append(out, finding{stmt.Pos(), "cancel function " + name + " is not followed by defer " + name + "()"})
			}
			continue
		}
		es, ok := stmt.(*ast.ExprStmt)
		if !ok {
			continue
		}
		sel, ok := methodCall(es.X)
		if !ok || unlockOf(sel.Sel.Name) == "" {
			continue
		}
		recv, m := sel.X, sel.Sel.Name
		if !deferCalls(next, recv, "", unlockOf(m)) {
			text := types.ExprString(recv)
			out = append(out, finding{es.Pos(), m + " of " + text + " is not followed by defer " + unlockOf(m)})
		}
	}
	return out
}

// deferCalls reports whether stmt is `defer recv.method()` (method non-empty) or
// `defer name()`.
func deferCalls(stmt ast.Stmt, recv ast.Expr, name, method string) bool {
	d, ok := stmt.(*ast.DeferStmt)
	if !ok {
		return false
	}
	if method == "" {
		id, ok := d.Call.Fun.(*ast.Ident)
		return ok && id.Name == name && len(d.Call.Args) == 0
	}
	sel, ok := methodCall(d.Call)
	return ok && sel.Sel.Name == method && types.ExprString(sel.X) == types.ExprString(recv)
}

// goroutines reports a `go` statement and a one-argument call of a `Go` or `TryGo`
// method (sync.WaitGroup, errgroup.Group) outside routineDir. routine.Group.Go takes
// a name and a function, so it is not matched.
func goroutines(file *ast.File, dir string) []finding {
	if dir == routineDir {
		return nil
	}
	var out []finding
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.GoStmt:
			out = append(out, finding{n.Pos(), "go statement outside " + routineDir})
		case *ast.CallExpr:
			if sel, ok := methodCall(n); ok && (sel.Sel.Name == "Go" || sel.Sel.Name == "TryGo") && len(n.Args) == 1 {
				out = append(out, finding{n.Pos(), sel.Sel.Name + " call outside " + routineDir})
			}
		}
		return true
	})
	return out
}

// resultCount reports a function, function literal, function type or interface
// method with three or more results unless they are `(T, bool, error)`.
func resultCount(file *ast.File, _ string) []finding {
	var out []finding
	ast.Inspect(file, func(n ast.Node) bool {
		ft, ok := n.(*ast.FuncType)
		if !ok || ft.Results == nil {
			return true
		}
		count := 0
		var types []ast.Expr
		for _, f := range ft.Results.List {
			k := max(len(f.Names), 1)
			count += k
			for range k {
				types = append(types, f.Type)
			}
		}
		if count >= 3 && (count > 3 || !isIdent(types[1], "bool") || !isIdent(types[2], "error")) {
			out = append(out, finding{ft.Pos(), fmt.Sprintf("%d results, want at most 2 or (T, bool, error)", count)})
		}
		return true
	})
	return out
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// errorInspectors maps an import path to the functions of it that inspect an error.
func errorInspectors() map[string][]string {
	return map[string][]string{
		"errors": {"Is", "As"},
		"github.com/lablup/backend.ai/internal/domain/errcode": {"KindOf"},
	}
}

// errorInspection reports errors.Is, errors.As and errcode.KindOf outside the directories of
// errorBoundaries.
func errorInspection(file *ast.File, dir string) []finding {
	exact, trees := errorBoundaries()
	if slices.Contains(exact, dir) {
		return nil
	}
	for _, t := range trees {
		if dir == t || strings.HasPrefix(dir, t+"/") {
			return nil
		}
	}
	// import name -> the names whose call inspects an error
	inspectors := map[string][]string{}
	for _, spec := range file.Imports {
		path := strings.Trim(spec.Path.Value, `"`)
		funcs, ok := errorInspectors()[path]
		if !ok {
			continue
		}
		name := path[strings.LastIndex(path, "/")+1:]
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name != "_" && name != "." {
			inspectors[name] = funcs
		}
	}
	var out []finding
	if len(inspectors) == 0 {
		return nil
	}
	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok && slices.Contains(inspectors[id.Name], sel.Sel.Name) {
			out = append(out, finding{sel.Pos(), id.Name + "." + sel.Sel.Name + " outside the error boundaries"})
		}
		return true
	})
	return out
}

// entityDir is the directory of the entity kinds and the name types.
const entityDir = "internal/domain/entity"

// nameTypes returns the name types of dir: the receiver types of a `KeyName` method. A
// directory that does not exist has none.
func nameTypes(fset *token.FileSet, dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Name.Name != "KeyName" || len(fn.Recv.List) != 1 {
				continue
			}
			if id, ok := fn.Recv.List[0].Type.(*ast.Ident); ok {
				names = append(names, id.Name)
			}
		}
	}
	slices.Sort(names)
	return names, nil
}

// nameConversions reports a conversion of a non-constant to a name type of the entity
// package, outside the `Parse<Name>` function of that type.
func nameConversions(names []string) check {
	return func(file *ast.File, dir string) []finding {
		if len(names) == 0 {
			return nil
		}
		qualifier := ""
		for _, spec := range file.Imports {
			if strings.Trim(spec.Path.Value, "\"`") != modulePath+entityDir {
				continue
			}
			qualifier = "entity"
			if spec.Name != nil {
				qualifier = spec.Name.Name
			}
		}
		inEntity := dir == entityDir
		if qualifier == "" && !inEntity {
			return nil
		}
		consts := constNames(file)
		var out []finding
		for _, decl := range file.Decls {
			owner := ""
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
				owner = fn.Name.Name
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) != 1 {
					return true
				}
				name := conversionTarget(call.Fun, qualifier, inEntity)
				if name == "" || !slices.Contains(names, name) {
					return true
				}
				if inEntity && owner == "Parse"+name || isConstString(call.Args[0], consts) {
					return true
				}
				out = append(out, finding{call.Pos(), "conversion to " + name + " of a value that is not a constant; use Parse" + name})
				return true
			})
		}
		return out
	}
}

// conversionTarget returns the type name of a call `qualifier.Name(x)`, or `Name(x)` in the
// entity package itself.
func conversionTarget(fun ast.Expr, qualifier string, inEntity bool) string {
	switch f := fun.(type) {
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok && qualifier != "" && id.Name == qualifier {
			return f.Sel.Name
		}
	case *ast.Ident:
		if inEntity {
			return f.Name
		}
	}
	return ""
}

// constNames returns the names a file declares with `const`, at any level.
func constNames(file *ast.File) map[string]bool {
	out := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if gen, ok := n.(*ast.GenDecl); ok && gen.Tok == token.CONST {
			for _, spec := range gen.Specs {
				for _, id := range spec.(*ast.ValueSpec).Names {
					out[id.Name] = true
				}
			}
		}
		return true
	})
	return out
}

// isConstString reports a string literal, a name declared with const and a sum or a
// parenthesis of those.
func isConstString(e ast.Expr, consts map[string]bool) bool {
	switch e := e.(type) {
	case *ast.BasicLit:
		return e.Kind == token.STRING
	case *ast.Ident:
		return consts[e.Name]
	case *ast.ParenExpr:
		return isConstString(e.X, consts)
	case *ast.BinaryExpr:
		return e.Op == token.ADD && isConstString(e.X, consts) && isConstString(e.Y, consts)
	}
	return false
}

// anyUse reports `any` and `interface{}` in non-test code of internal/ and cmd/ outside
// anyBoundaries. A generic constraint (`[T any]`) and a method `Scan(any) error` are
// allowed. A name `any` that the file declares (a variable, a parameter) is not the type.
func anyUse(file *ast.File, dir string) []finding {
	if !inAnyScope(dir) || slices.Contains(anyBoundaries(), dir) {
		return nil
	}
	allowed := map[ast.Node]bool{}
	allowType := func(fields *ast.FieldList) {
		if fields == nil {
			return
		}
		for _, f := range fields.List {
			allowed[f.Type] = true
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			allowType(n.Type.TypeParams)
			if isScanner(n) {
				allowType(n.Type.Params)
			}
		case *ast.TypeSpec:
			allowType(n.TypeParams)
		}
		return true
	})
	var out []finding
	for _, id := range file.Unresolved {
		if id.Name == "any" && !allowed[id] {
			out = append(out, finding{id.Pos(), "any outside a generic constraint and the any boundaries"})
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if it, ok := n.(*ast.InterfaceType); ok && len(it.Methods.List) == 0 && !allowed[it] {
			out = append(out, finding{it.Pos(), "interface{} outside a generic constraint and the any boundaries"})
		}
		return true
	})
	slices.SortFunc(out, func(a, b finding) int { return int(a.pos - b.pos) })
	return out
}

// inAnyScope reports the directories of internal/ and cmd/.
func inAnyScope(dir string) bool {
	for _, root := range []string{"internal", "cmd"} {
		if dir == root || strings.HasPrefix(dir, root+"/") {
			return true
		}
	}
	return false
}

// isScanner reports a method `Scan(src any) error`, the method of sql.Scanner.
func isScanner(fn *ast.FuncDecl) bool {
	t := fn.Type
	if fn.Recv == nil || fn.Name.Name != "Scan" || t.Params == nil || len(t.Params.List) != 1 || len(t.Params.List[0].Names) > 1 {
		return false
	}
	_, variadic := t.Params.List[0].Type.(*ast.Ellipsis)
	return !variadic && t.Results != nil && len(t.Results.List) == 1 && isIdent(t.Results.List[0].Type, "error")
}
