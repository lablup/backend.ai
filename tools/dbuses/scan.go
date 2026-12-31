package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/lablup/backend.ai/tools/internal/migration"
)

// source is what a Go file says about the database.
type source struct {
	calls    bool     // calls dbtest.New or dbtest.ReadOnly
	words    []string // the words of its string literals
	tables   []string // the tables of the schema constants it names
	catalog  bool     // reads the catalog
	dynamic  bool     // builds the name of a relation
	reads    bool     // reads files or names a file of SQL
	testMain bool     // declares TestMain
	useCall  bool     // calls useTables
	tagged   bool     // has the integration build tag
	name     string   // package name
}

// patterns are the regular expressions of the SQL in a string literal.
type patterns struct {
	word, catalog, sqlFile, cut, verb *regexp.Regexp
	readers                           map[string][]string // import path -> functions that read files
}

func newPatterns() patterns {
	return patterns{
		word:    regexp.MustCompile(`[a-z0-9_]+`),
		sqlFile: regexp.MustCompile(`(^|[\w*-])\.sql\b|sqlc\.ya?ml`),
		readers: map[string][]string{
			"os":                             {"ReadFile", "Open", "OpenFile", "ReadDir", "DirFS", "OpenRoot", "OpenInRoot"},
			"io/fs":                          {"ReadFile", "ReadDir", "Glob", "WalkDir", "Sub"},
			"path/filepath":                  {"Glob", "Walk", "WalkDir"},
			"go/parser":                      {"ParseFile", "ParseDir"},
			"os/exec":                        {"Command", "CommandContext"},
			"golang.org/x/tools/go/packages": {"Load"},
		},
		catalog: regexp.MustCompile(`(?i)\b(information_schema|pg_catalog|regclass|to_regclass|pg_get_\w+def|` +
			`pg_(class|attribute|attrdef|constraint|index|indexes|tables|type|enum|proc|trigger|namespace|views|matviews|depend|inherits|sequences?))\b`),
		// A literal that ends where the name of a relation, or the rest of it, is appended.
		cut: regexp.MustCompile(`\b(FROM|JOIN|INTO|UPDATE|TABLE)\s+(public\.)?"?([a-z0-9]+_)*$`),
		// A format verb in the place of the name of a relation.
		verb: regexp.MustCompile(`\b(FROM|JOIN|INTO|UPDATE|TABLE)\s+(IF (NOT )?EXISTS\s+)?(ONLY\s+)?(public\.)?"?([a-z0-9]+_)*%`),
	}
}

// schemaConstants maps the name of a constant of the schema package to its table.
func schemaConstants(path string) (map[string]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || len(spec.Names) != 1 || len(spec.Values) != 1 {
			return true
		}
		if value, ok := literal(spec.Values[0]); ok {
			out[spec.Names[0].Name], _, _ = strings.Cut(value, ".")
		}
		return false
	})
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: no schema constant", path)
	}
	return out, nil
}

func literal(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(lit.Value)
	return value, err == nil
}

// reader reads the Go files of the module.
type reader struct {
	patterns  patterns
	constants map[string]string
	module    string
	files     map[string]source
}

func (r *reader) read(path string) (source, error) {
	if s, ok := r.files[path]; ok {
		return s, nil
	}
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
	if err != nil {
		return source{}, err
	}
	s := source{name: file.Name.Name, tagged: integrationTagged(file)}
	names := fileImports{dbtest: "-", schema: "-", frame: r.frame(path), paths: map[string]string{}}
	for _, spec := range file.Imports {
		names.add(r.module, spec)
	}
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "TestMain" && testingM(fn) {
			s.testMain = true
		}
		if decl, ok := decl.(*ast.GenDecl); ok && decl.Tok == token.IMPORT {
			continue
		}
		names.assigned = assignments(decl)
		ast.Inspect(decl, func(n ast.Node) bool {
			r.node(&s, names, n)
			return true
		})
	}
	r.files[path] = s
	return s, nil
}

// fileImports is what the names of a file stand for.
type fileImports struct {
	dbtest, schema string
	paths          map[string]string // name -> import path
	// frame is set in a package whose ident, tableIdent and fromSQL take the relation from a
	// schema.Table, which the compiler checks.
	frame    bool
	assigned map[string][]ast.Expr // of the declaration that is read
}

func (r *reader) frame(path string) bool {
	dir := filepath.ToSlash(filepath.Dir(path))
	return strings.HasSuffix(dir, "/internal/store/api/search") || strings.HasSuffix(dir, "/internal/store/api/usagebucket")
}

// assignments returns the expressions assigned to each variable name of the declaration. A
// name that also takes a value no expression spells is not in it: a parameter, a range
// variable, one of several results and one whose address is taken.
func assignments(decl ast.Decl) map[string][]ast.Expr {
	c := assigned{values: map[string][]ast.Expr{}, unknown: map[string]bool{}}
	ast.Inspect(decl, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			c.assign(n)
		case *ast.FuncType:
			for _, field := range slices.Concat(fields(n.Params), fields(n.Results)) {
				for _, name := range field.Names {
					c.lose(name)
				}
			}
		case *ast.RangeStmt:
			c.lose(n.Key)
			c.lose(n.Value)
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				c.lose(n.X)
			}
		}
		return true
	})
	for name := range c.unknown {
		delete(c.values, name)
	}
	return c.values
}

type assigned struct {
	values  map[string][]ast.Expr
	unknown map[string]bool
}

func (c assigned) lose(expr ast.Expr) {
	if id, ok := expr.(*ast.Ident); ok {
		c.unknown[id.Name] = true
	}
}

// assign records `=` and `:=`; another assignment appends and keeps the start of the value.
func (c assigned) assign(stmt *ast.AssignStmt) {
	if stmt.Tok != token.ASSIGN && stmt.Tok != token.DEFINE {
		return
	}
	for i, left := range stmt.Lhs {
		id, ok := left.(*ast.Ident)
		switch {
		case !ok:
		case len(stmt.Lhs) != len(stmt.Rhs):
			c.lose(id)
		default:
			c.values[id.Name] = append(c.values[id.Name], stmt.Rhs[i])
		}
	}
}

func fields(list *ast.FieldList) []*ast.Field {
	if list == nil {
		return nil
	}
	return list.List
}

func (f *fileImports) add(module string, spec *ast.ImportSpec) {
	path, _ := literal(spec.Path)
	name := filepath.Base(path)
	if spec.Name != nil {
		name = spec.Name.Name
	}
	f.paths[name] = path
	switch path {
	case module + "/internal/dbtest":
		f.dbtest = name
	case module + "/internal/store/common/schema":
		f.schema = name
	}
}

func (r *reader) node(s *source, names fileImports, n ast.Node) {
	switch n := n.(type) {
	case *ast.BasicLit:
		if value, ok := literal(n); ok {
			s.words = append(s.words, r.patterns.word.FindAllString(strings.ToLower(value), -1)...)
			s.catalog = s.catalog || r.patterns.catalog.MatchString(value)
			s.reads = s.reads || r.patterns.sqlFile.MatchString(value)
			s.dynamic = s.dynamic || r.patterns.verb.MatchString(value)
		}
	case *ast.SelectorExpr:
		x, ok := n.X.(*ast.Ident)
		if !ok {
			return
		}
		if x.Name == names.dbtest && (n.Sel.Name == "New" || n.Sel.Name == "ReadOnly") {
			s.calls = true
		}
		s.reads = s.reads || slices.Contains(r.patterns.readers[names.paths[x.Name]], n.Sel.Name)
		if table, ok := r.constants[n.Sel.Name]; ok && x.Name == names.schema {
			s.tables = append(s.tables, table)
		}
	case *ast.CallExpr:
		if fn, ok := n.Fun.(*ast.Ident); ok && fn.Name == "useTables" {
			s.useCall = true
		}
		for _, arg := range n.Args {
			s.dynamic = s.dynamic || r.cutAlone(arg)
		}
	case *ast.BinaryExpr:
		if n.Op == token.ADD {
			s.dynamic = s.dynamic || r.cutBefore(n, names)
		}
	case *ast.AssignStmt:
		for _, value := range n.Rhs {
			s.dynamic = s.dynamic || r.cutAlone(value)
		}
	}
}

// cutAlone reports whether expr is a literal, not concatenated here, that ends where the name
// of a relation is appended.
func (r *reader) cutAlone(expr ast.Expr) bool {
	value, ok := literal(expr)
	return ok && r.patterns.cut.MatchString(value)
}

// cutBefore reports whether the concatenation appends to such a literal something other than
// the name of a table the files spell.
func (r *reader) cutBefore(n *ast.BinaryExpr, names fileImports) bool {
	left := n.X
	if sum, ok := left.(*ast.BinaryExpr); ok && sum.Op == token.ADD {
		left = sum.Y
	}
	return r.cutAlone(left) && !spelledTable(n.Y, names)
}

// spelledTable reports whether the name expr starts with is one the files spell: a literal, a
// schema constant, a table of the search frame, or a variable that holds only these.
func spelledTable(expr ast.Expr, names fileImports) bool {
	return spelled(expr, names, map[string]bool{})
}

func spelled(expr ast.Expr, names fileImports, seen map[string]bool) bool {
	switch e := expr.(type) {
	case *ast.BasicLit:
		return true
	case *ast.ParenExpr:
		return spelled(e.X, names, seen)
	case *ast.BinaryExpr:
		return spelled(e.X, names, seen)
	case *ast.SelectorExpr:
		x, ok := e.X.(*ast.Ident)
		return ok && x.Name == names.schema
	case *ast.Ident:
		values := names.assigned[e.Name]
		if seen[e.Name] {
			return true
		}
		seen[e.Name] = true
		return len(values) > 0 && !slices.ContainsFunc(values, func(v ast.Expr) bool { return !spelled(v, names, seen) })
	case *ast.CallExpr:
		return spelledCall(e, names, seen)
	}
	return false
}

func spelledCall(e *ast.CallExpr, names fileImports, seen map[string]bool) bool {
	switch fn := e.Fun.(type) {
	case *ast.Ident:
		if fn.Name == "string" && len(e.Args) == 1 {
			return spelled(e.Args[0], names, seen)
		}
		return names.frame && (fn.Name == "tableIdent" || fn.Name == "ident")
	case *ast.SelectorExpr:
		return names.frame && fn.Sel.Name == "fromSQL"
	}
	return false
}

func testingM(fn *ast.FuncDecl) bool {
	params := fn.Type.Params.List
	if len(params) != 1 {
		return false
	}
	star, ok := params[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "M"
}

func integrationTagged(file *ast.File) bool {
	for _, group := range file.Comments {
		if group.Pos() < file.Package && slices.ContainsFunc(group.List, func(c *ast.Comment) bool {
			return c.Text == "//go:build integration"
		}) {
			return true
		}
	}
	return false
}

// scanner decides the tables of the test binaries.
type scanner struct {
	module module
	hashes *migration.Hashes
	reader *reader
}

func newScanner(m module, hashes *migration.Hashes) (*scanner, error) {
	schema := m.packages[m.path+"/internal/store/common/schema"]
	constants, err := schemaConstants(filepath.Join(schema.Dir, "tables.go"))
	if err != nil {
		return nil, err
	}
	r := &reader{patterns: newPatterns(), constants: constants, module: m.path, files: map[string]source{}}
	return &scanner{module: m, hashes: hashes, reader: r}, nil
}

// infrastructure reports whether the package makes the databases of tests: its SQL is not
// what a test reads.
func (s *scanner) infrastructure(path string) bool {
	return slices.Contains([]string{
		"/internal/dbtest", "/internal/dbtest/templatedb", "/internal/dbtest/testdb",
		"/internal/dbtest/migrationtest", "/internal/store/common/migrate",
		"/internal/store/common/schema",
	}, strings.TrimPrefix(path, s.module.path))
}

// binary is what the files of a test binary say together.
type binary struct {
	source
	testName string // package of TestMain, "" when there is none
	untagged bool
}

func (b *binary) add(s source) {
	b.calls = b.calls || s.calls
	b.catalog = b.catalog || s.catalog
	b.dynamic = b.dynamic || s.dynamic
	b.reads = b.reads || s.reads
	b.words = append(b.words, s.words...)
	b.tables = append(b.tables, s.tables...)
}

// scan reads the files of the test binary of the package: its own, the test files and those
// of the packages it depends on.
func (s *scanner) scan(path string) (binary, error) {
	var out binary
	self := s.module.packages[path]
	for _, name := range slices.Concat(self.TestGoFiles, self.XTestGoFiles) {
		if name == generatedFile {
			continue
		}
		file, err := s.reader.read(filepath.Join(self.Dir, name))
		if err != nil {
			return binary{}, err
		}
		out.add(file)
		out.untagged = out.untagged || !file.tagged
		out.useCall = out.useCall || file.useCall
		if file.testMain {
			out.testName = file.name
		}
	}
	deps := append(slices.Clone(s.module.tests[path]), path)
	slices.Sort(deps)
	for _, dep := range slices.Compact(deps) {
		if dep != path && s.infrastructure(dep) || strings.HasSuffix(dep, "/internal/store/common/schema") {
			continue
		}
		pkg := s.module.packages[dep]
		for _, name := range pkg.GoFiles {
			file, err := s.reader.read(filepath.Join(pkg.Dir, name))
			if err != nil {
				return binary{}, err
			}
			out.add(file)
		}
	}
	// The tests of dbtest itself call New without the package name.
	out.calls = out.calls || path == s.module.path+"/internal/dbtest"
	return out, nil
}

// lines returns the lines of `dbtest.Uses` for the test binary of the package, and why they are
// the whole schema, "" when they are tables.
func (s *scanner) lines(path string, b binary) ([]string, string) {
	whole := []string{"schema " + s.hashes.Schema}
	switch {
	case !strings.HasPrefix(path, s.module.path+"/internal/store/"):
		return whole, "the package is outside internal/store"
	case b.catalog:
		return whole, "the code reads the catalog"
	case b.reads:
		return whole, "the code reads a file, which may hold SQL"
	case b.dynamic:
		return whole, "the code builds the name of a relation"
	}
	tables := map[string]bool{}
	for _, table := range b.tables {
		tables[table] = true
	}
	for _, word := range b.words {
		tables[word] = true
		if function, ok := s.hashes.Functions[word]; ok {
			if function.All {
				return whole, "the DB function " + word + " reads tables that cannot be decided"
			}
			for _, table := range function.Tables {
				tables[table] = true
			}
		}
	}
	var out []string
	for table := range tables {
		if hash, ok := s.hashes.Tables[table]; ok {
			out = append(out, table+" "+hash)
		}
	}
	if len(out) == 0 {
		return whole, "no table was found"
	}
	slices.Sort(out)
	return out, ""
}
