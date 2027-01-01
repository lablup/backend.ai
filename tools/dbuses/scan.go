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
	calls    token.Position // the first call of dbtest.New or dbtest.ReadOnly
	words    []word         // the words of its string literals
	tables   []string       // the tables of the schema constants it names
	catalog  token.Position // where it first reads the catalog
	dynamic  token.Position // where it first builds the name of a relation
	reads    token.Position // where it first reads files or names a file of SQL
	testMain bool           // declares TestMain
	useCall  bool           // calls useTables
	tagged   bool           // has the integration build tag
	name     string         // package name
}

// word is a word of a string literal.
type word struct {
	text string
	at   token.Position
}

// mark keeps the first position.
func mark(first *token.Position, at token.Position) {
	if !first.IsValid() {
		*first = at
	}
}

// patterns are the regular expressions of the SQL in a string literal.
type patterns struct {
	word, catalog, sqlFile, lock, cut, verb, closed, subquery *regexp.Regexp
	readers                                                   map[string][]string // import path -> functions that read files
}

func newPatterns() patterns {
	// before is what comes before the name of a relation: a keyword, or the comma of a FROM list.
	const before = `(\b(FROM|JOIN|INTO|UPDATE|TABLE|USING|TRUNCATE)\s+((IF (NOT )?EXISTS|ONLY)\s+)?` +
		`|\bFROM\s+([a-z0-9_."]+(\s+(AS\s+)?[a-z0-9_]+)?\s*,\s*)+)(public\.)?"?`
	// An opening parenthesis with its query. Alone, the name of a relation may follow it.
	const subquery = `\(\s*(SELECT|VALUES|WITH)\b`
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
		// The words of a row lock, of ON CONFLICT and of the revocation of a role, which no name
		// of a relation follows.
		lock: regexp.MustCompile(`\b((FOR( NO KEY)?|DO)\s+UPDATE|REVOKE\s+[A-Za-z0-9_]+\s+FROM)\b`),
		// A literal that ends where the name of a relation, or the rest of it, is appended.
		cut: regexp.MustCompile(before + `([a-z0-9]+_)*$`),
		// A format verb in the place of the name of a relation.
		verb: regexp.MustCompile(before + `([a-z0-9]+_)*%`),
		// A literal that ends the name it starts with, or starts a subquery.
		closed:   regexp.MustCompile(`^\s*(` + subquery + `|"?(public\.)?"?[a-z0-9_]+"?[\s,();])`),
		subquery: regexp.MustCompile(`^\s*` + subquery),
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
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
	if err != nil {
		return source{}, err
	}
	s := source{name: file.Name.Name, tagged: integrationTagged(file)}
	names := fileImports{
		fset:   fset,
		dbtest: "-", schema: "-", frame: r.frame(path), paths: map[string]string{},
		verified: map[*ast.BasicLit]bool{}, inner: map[ast.Expr]bool{},
	}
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
		names.assigned, names.escaped, names.selected = assignments(decl), escapes(decl), selections(decl)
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
	fset           *token.FileSet
	dbtest, schema string
	paths          map[string]string // name -> import path
	// frame is set in a package whose ident, tableIdent and fromSQL take the relation from a
	// schema.Table, which the compiler checks.
	frame    bool
	assigned map[string][]ast.Expr          // of the declaration that is read
	escaped  map[string]bool                // of the declaration that is read
	selected map[string][]*ast.SelectorExpr // of the declaration that is read
	verified map[*ast.BasicLit]bool         // literals cut before a name, followed by one that is spelled
	inner    map[ast.Expr]bool              // sums that are a part of a longer chain
}

func (r *reader) frame(path string) bool {
	dir := filepath.ToSlash(filepath.Dir(path))
	return strings.HasSuffix(dir, "/internal/store/api/search") || strings.HasSuffix(dir, "/internal/store/api/usagebucket")
}

// assignments returns the expressions assigned to each variable name of the declaration. A
// name that also takes a value no expression spells is not in it: a parameter, one of several
// results, one whose address is taken and one a part of which is written. A range variable
// takes the elements or the keys of what it ranges over.
func assignments(decl ast.Decl) map[string][]ast.Expr {
	c := assigned{values: map[string][]ast.Expr{}, unknown: map[string]bool{}}
	ast.Inspect(decl, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			c.assign(n)
		case *ast.ValueSpec:
			c.declare(n)
		case *ast.FuncType:
			for _, field := range slices.Concat(fields(n.Params), fields(n.Results)) {
				for _, name := range field.Names {
					c.lose(name)
				}
			}
		case *ast.RangeStmt:
			c.ranged(n)
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				c.lose(root(n.X))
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

// ranged records the key of a range statement as a key of the map it ranges over, and the
// value as an element. The key of a slice, and what is not a composite literal, cannot be read.
func (c assigned) ranged(stmt *ast.RangeStmt) {
	switch key := stmt.Key.(type) {
	case nil:
	case *ast.Ident:
		c.values[key.Name] = append(c.values[key.Name], mapKey{stmt.X})
	default:
		c.lose(root(key))
	}
	switch value := stmt.Value.(type) {
	case nil:
	case *ast.Ident:
		c.values[value.Name] = append(c.values[value.Name], &ast.IndexExpr{X: stmt.X})
	default:
		c.lose(root(value))
	}
}

// declare records the values of a `var` or `const`; one without a value holds nothing.
func (c assigned) declare(spec *ast.ValueSpec) {
	for i, name := range spec.Names {
		switch {
		case len(spec.Values) == 0:
		case len(spec.Names) != len(spec.Values):
			c.lose(name)
		default:
			c.values[name.Name] = append(c.values[name.Name], spec.Values[i])
		}
	}
}

// assign records `=` and `:=`. Another assignment, such as `+=`, makes the value unknown.
func (c assigned) assign(stmt *ast.AssignStmt) {
	if stmt.Tok != token.ASSIGN && stmt.Tok != token.DEFINE {
		for _, left := range stmt.Lhs {
			c.lose(root(left))
		}
		return
	}
	for i, left := range stmt.Lhs {
		id, ok := left.(*ast.Ident)
		switch {
		case !ok:
			c.lose(root(left))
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
			at := names.fset.Position(n.Pos())
			r.addWords(s, value, at)
			if r.patterns.catalog.MatchString(value) {
				mark(&s.catalog, at)
			}
			if r.patterns.sqlFile.MatchString(value) {
				mark(&s.reads, at)
			}
			sql := r.patterns.lock.ReplaceAllString(value, "")
			if r.patterns.verb.MatchString(sql) || !names.verified[n] && r.patterns.cut.MatchString(sql) {
				mark(&s.dynamic, at)
			}
		}
	case *ast.SelectorExpr:
		x, ok := n.X.(*ast.Ident)
		if !ok {
			return
		}
		if x.Name == names.dbtest && (n.Sel.Name == "New" || n.Sel.Name == "ReadOnly") {
			mark(&s.calls, names.fset.Position(n.Pos()))
		}
		if slices.Contains(r.patterns.readers[names.paths[x.Name]], n.Sel.Name) {
			mark(&s.reads, names.fset.Position(n.Pos()))
		}
		if table, ok := r.constants[n.Sel.Name]; ok && x.Name == names.schema {
			s.tables = append(s.tables, table)
		}
	case *ast.BinaryExpr:
		if n.Op == token.ADD && !names.inner[n] {
			r.concatenation(s, names, n)
		}
	case *ast.CallExpr:
		if fn, ok := n.Fun.(*ast.Ident); ok && fn.Name == "useTables" {
			s.useCall = true
		}
	}
}

// concatenation checks the names that follow the literals cut before one. It marks a
// literal verified when the name is spelled, and records the words of a name the literals
// make together.
func (r *reader) concatenation(s *source, names fileImports, n *ast.BinaryExpr) {
	for sum := n; sum != nil; sum, _ = sum.X.(*ast.BinaryExpr) {
		names.inner[sum], names.inner[sum.Y] = true, true
	}
	parts := terms(n)
	if whole, ok := joined(parts); ok {
		r.addWords(s, whole, names.fset.Position(n.Pos()))
	}
	for i, part := range parts[:len(parts)-1] {
		lit, ok := part.(*ast.BasicLit)
		if !ok {
			continue
		}
		value, ok := literal(lit)
		if ok && r.patterns.cut.MatchString(r.patterns.lock.ReplaceAllString(value, "")) && r.spelledName(parts[i+1:], names) {
			names.verified[lit] = true
		}
	}
}

func (r *reader) addWords(s *source, text string, at token.Position) {
	for _, found := range r.patterns.word.FindAllString(strings.ToLower(text), -1) {
		s.words = append(s.words, word{text: found, at: at})
	}
}

// spelledName reports whether the terms start with a relation name the files spell.
func (r *reader) spelledName(parts []ast.Expr, names fileImports) bool {
	n := 0
	var name strings.Builder
	for ; n < len(parts); n++ {
		value, ok := literal(parts[n])
		if !ok {
			break
		}
		name.WriteString(value)
	}
	switch {
	case n == len(parts):
		return true
	case n > 0:
		return r.patterns.closed.MatchString(name.String())
	}
	switch r.kind(parts[0], names) {
	case closedName:
		return true
	case openName:
		if len(parts) == 1 {
			return true
		}
		next, ok := literal(parts[1])
		return ok && strings.IndexAny(next, " \n\t,();") == 0
	}
	return false
}

// terms returns the operands of a chain of `+` in order.
func terms(expr ast.Expr) []ast.Expr {
	if sum, ok := expr.(*ast.BinaryExpr); ok && sum.Op == token.ADD {
		return append(terms(sum.X), terms(sum.Y)...)
	}
	return []ast.Expr{expr}
}

// joined returns the text of the terms when every one is a literal.
func joined(parts []ast.Expr) (string, bool) {
	var out strings.Builder
	for _, part := range parts {
		value, ok := literal(part)
		if !ok {
			return "", false
		}
		out.WriteString(value)
	}
	return out.String(), true
}

// nameKind is what an expression says of the relation name it starts with.
type nameKind int

const (
	unknownName nameKind = iota
	openName             // spelled, and text appended to it changes it
	closedName           // spelled, or a subquery, and ended
)

// kind returns the kind of the name of expr: a literal, a schema constant, a table of the
// search frame, or a variable, an element or a field that holds only these.
func (r *reader) kind(expr ast.Expr, names fileImports) nameKind {
	switch e := expr.(type) {
	case *ast.BasicLit:
		value, _ := literal(e)
		return r.textKind(value)
	case *ast.ParenExpr:
		return r.kind(e.X, names)
	case *ast.BinaryExpr:
		parts := terms(e)
		if value, ok := joined(parts); ok {
			return r.textKind(value)
		}
		if first, ok := literal(parts[0]); ok && r.patterns.subquery.MatchString(first) {
			return closedName
		}
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok && x.Name == names.schema {
			return openName
		}
		return r.valuesKind(e, names)
	case *ast.Ident, *ast.IndexExpr:
		return r.valuesKind(e, names)
	case *ast.CallExpr:
		return r.callKind(e, names)
	}
	return unknownName
}

func (r *reader) textKind(value string) nameKind {
	if r.patterns.closed.MatchString(value) {
		return closedName
	}
	return openName
}

// valuesKind is the weakest kind of the values of expr.
func (r *reader) valuesKind(expr ast.Expr, names fileImports) nameKind {
	values, ok := r.values(expr, names, map[ast.Expr]bool{})
	if !ok {
		return unknownName
	}
	out := unknownName
	for i, value := range values {
		if k := r.kind(value, names); i == 0 || k < out {
			out = k
		}
	}
	return out
}

func (r *reader) callKind(e *ast.CallExpr, names fileImports) nameKind {
	switch fn := e.Fun.(type) {
	case *ast.Ident:
		if fn.Name == "string" && len(e.Args) == 1 {
			return r.kind(e.Args[0], names)
		}
		if names.frame && (fn.Name == "tableIdent" || fn.Name == "ident") {
			return closedName
		}
	case *ast.SelectorExpr:
		if names.frame && fn.Sel.Name == "fromSQL" {
			return closedName
		}
	}
	return unknownName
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
	// template is the line of templateLine.
	template string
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
	own      bool // is the tests of dbtest itself
}

func (b *binary) add(s source) {
	mark(&b.calls, s.calls)
	mark(&b.catalog, s.catalog)
	mark(&b.dynamic, s.dynamic)
	mark(&b.reads, s.reads)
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
	out.own = path == s.module.path+"/internal/dbtest"
	return out, nil
}

// lines returns the lines of `dbtest.Uses` for the test binary of the package, and every cause
// that makes them the whole schema, none when they are tables.
func (s *scanner) lines(path string, b binary) ([]string, []cause) {
	var causes []cause
	add := func(c cause) {
		if !slices.ContainsFunc(causes, func(old cause) bool { return old.reason == c.reason }) {
			causes = append(causes, c)
		}
	}
	if !strings.HasPrefix(path, s.module.path+"/internal/store/") {
		add(cause{reason: outsideStore, text: string(outsideStore), at: b.calls})
	}
	for _, found := range []cause{
		{reason: readsCatalog, text: string(readsCatalog), at: b.catalog},
		{reason: readsFile, text: string(readsFile), at: b.reads},
		{reason: buildsName, text: string(buildsName), at: b.dynamic},
	} {
		if found.at.IsValid() {
			add(found)
		}
	}
	tables := map[string]bool{}
	for _, table := range b.tables {
		tables[table] = true
	}
	for _, w := range b.words {
		if slices.Contains(s.hashes.Others, w.text) {
			add(cause{reason: relationWithoutHash, text: "the relation " + w.text + " has no hash of its own", at: w.at})
		}
		tables[w.text] = true
		if function, ok := s.hashes.Functions[w.text]; ok {
			if function.All {
				add(cause{reason: undecidedFunction, text: "the DB function " + w.text + " reads tables that cannot be decided", at: w.at})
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
		add(cause{reason: noTable, text: string(noTable), at: b.calls})
	}
	if len(causes) > 0 {
		return []string{"schema " + s.hashes.Schema}, causes
	}
	slices.Sort(out)
	return out, nil
}
