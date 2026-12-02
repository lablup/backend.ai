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
// file is not checked for goroutines. No file is exempt for the other checks,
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
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// A check returns one finding per violation in the file.
// dir is the slash-separated directory of the file relative to the root.
type check func(file *ast.File, dir string) []finding

type finding struct {
	pos token.Pos
	msg string
}

// checks returns the checks of a file. A test file is not checked for goroutines.
func checks(test bool) []check {
	list := []check{blankImports, initFuncs, packageVars, embeds, releaseDefer}
	if !test {
		list = append(list, goroutines)
	}
	return list
}

// routineDir is the only directory that may start goroutines in non-test code.
const routineDir = "internal/routine"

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
	generated := regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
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
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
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
		for _, c := range checks(strings.HasSuffix(path, "_test.go")) {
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

// methodCall returns the receiver expression and the method name of `x.M(...)`.
func methodCall(e ast.Expr) (recv ast.Expr, method string, ok bool) {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return nil, "", false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil, "", false
	}
	return sel.X, sel.Sel.Name, true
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
				if _, m, ok := methodCall(n); ok && m == "Cleanup" {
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
				if recv, m, ok := methodCall(n); ok && isReleaseMethod(m) && !isOwnerField(recv, owner) {
					out = append(out, finding{n.Pos(), m + " of " + types.ExprString(recv) + " outside defer"})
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
		recv, m, ok := methodCall(es.X)
		if !ok || unlockOf(m) == "" {
			continue
		}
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
	r, m, ok := methodCall(d.Call)
	return ok && m == method && types.ExprString(r) == types.ExprString(recv)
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
			if _, m, ok := methodCall(n); ok && (m == "Go" || m == "TryGo") && len(n.Args) == 1 {
				out = append(out, finding{n.Pos(), m + " call outside " + routineDir})
			}
		}
		return true
	})
	return out
}
