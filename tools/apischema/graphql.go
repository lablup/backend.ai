package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/formatter"
	"github.com/vektah/gqlparser/v2/parser"
)

const (
	gqlSnapshot = "api/legacy/graphql/v2-schema.graphql"
	gqlDir      = "api/graphql"
	gqlExt      = ".graphqls"
	gqlCommon   = "common"
)

// gqlRootNames are the operation types when the schema definition names none.
var gqlRootNames = map[string]string{"query": "Query", "mutation": "Mutation", "subscription": "Subscription"}

func parseGQL(name string, data []byte) (*ast.SchemaDocument, error) {
	doc, err := parser.ParseSchema(&ast.Source{Name: name, Input: string(data)})
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", name, err)
	}
	return doc, nil
}

func formatGQL(doc *ast.SchemaDocument) string {
	var buf bytes.Buffer
	formatter.NewFormatter(&buf, formatter.WithIndent("  ")).FormatSchemaDocument(doc)
	return buf.String()
}

// formatFile formats a split file with a blank line between the elements.
func formatFile(doc *ast.SchemaDocument) string {
	var parts []string
	one := func(d *ast.SchemaDocument) { parts = append(parts, formatGQL(d)) }
	for _, sd := range doc.Schema {
		one(&ast.SchemaDocument{Schema: ast.SchemaDefinitionList{sd}})
	}
	for _, sd := range doc.SchemaExtension {
		one(&ast.SchemaDocument{SchemaExtension: ast.SchemaDefinitionList{sd}})
	}
	for _, d := range doc.Directives {
		one(&ast.SchemaDocument{Directives: ast.DirectiveDefinitionList{d}})
	}
	for _, d := range doc.Definitions {
		one(&ast.SchemaDocument{Definitions: ast.DefinitionList{d}})
	}
	for _, d := range doc.Extensions {
		one(&ast.SchemaDocument{Extensions: ast.DefinitionList{d}})
	}
	for _, d := range doc.DirectiveExtensions {
		one(&ast.SchemaDocument{DirectiveExtensions: ast.DirectiveDefinitionList{d}})
	}
	return strings.Join(parts, "\n")
}

// gqlRoots returns the operation type names of the schema definition.
func gqlRoots(doc *ast.SchemaDocument) map[string]bool {
	roots := map[string]bool{}
	add := func(list ast.SchemaDefinitionList) {
		for _, sd := range list {
			for _, op := range sd.OperationTypes {
				roots[op.Type] = true
			}
		}
	}
	add(doc.Schema)
	add(doc.SchemaExtension)
	if len(roots) == 0 {
		for _, n := range gqlRootNames {
			roots[n] = true
		}
	}
	return roots
}

// words splits a type name at camel-case boundaries: ImageV2Alias is Image, V2, Alias.
func words(name string) []string {
	r := []rune(name)
	var out []string
	start := 0
	for i := 1; i < len(r); i++ {
		prev, cur := r[i-1], r[i]
		if !unicode.IsUpper(cur) {
			continue
		}
		acronymEnd := unicode.IsUpper(prev) && i+1 < len(r) && unicode.IsLower(r[i+1])
		if unicode.IsLower(prev) || unicode.IsDigit(prev) || acronymEnd {
			out = append(out, string(r[start:i]))
			start = i
		}
	}
	return append(out, string(r[start:]))
}

func snake(name string) string {
	w := words(name)
	for i := range w {
		w[i] = strings.ToLower(w[i])
	}
	return strings.Join(w, "_")
}

// gqlEntity is an entity with the keys a type name is matched against: its
// words joined, and without a trailing version word (`V2`).
type gqlEntity struct {
	name string
	keys []string
}

// gqlItem is a type definition or a type extension of the snapshot.
type gqlItem struct {
	def *ast.Definition
	ext bool
}

// gqlReferrer is a type or a root field that names another type.
type gqlReferrer struct {
	name  string
	field *ast.FieldDefinition
}

type gqlSplitter struct {
	items      []gqlItem
	roots      map[string]bool
	known      map[string]bool
	entities   []gqlEntity
	owner      map[string]string
	fieldOwner map[*ast.FieldDefinition]string
	rootFields []*ast.FieldDefinition
	refBy      map[string][]gqlReferrer
}

func fieldTypeNames(f *ast.FieldDefinition) []string {
	names := []string{f.Type.Name()}
	for _, a := range f.Arguments {
		names = append(names, a.Type.Name())
	}
	return names
}

func newGQLSplitter(doc *ast.SchemaDocument) *gqlSplitter {
	s := &gqlSplitter{
		roots:      gqlRoots(doc),
		known:      map[string]bool{},
		owner:      map[string]string{},
		fieldOwner: map[*ast.FieldDefinition]string{},
		refBy:      map[string][]gqlReferrer{},
	}
	for _, d := range doc.Definitions {
		s.items = append(s.items, gqlItem{def: d})
		s.known[d.Name] = true
	}
	for _, d := range doc.Extensions {
		s.items = append(s.items, gqlItem{def: d, ext: true})
		s.known[d.Name] = true
	}
	seen := map[string]bool{}
	for _, it := range s.items {
		if it.def.Kind != ast.Object || !isNode(it.def) || special(it.def.Name) || seen[it.def.Name] {
			continue
		}
		seen[it.def.Name] = true
		s.entities = append(s.entities, newGQLEntity(it.def.Name))
	}
	sort.Slice(s.entities, func(i, j int) bool { return s.entities[i].name < s.entities[j].name })
	for _, it := range s.items {
		if s.roots[it.def.Name] {
			s.rootFields = append(s.rootFields, it.def.Fields...)
			for _, f := range it.def.Fields {
				for _, n := range fieldTypeNames(f) {
					s.refBy[n] = append(s.refBy[n], gqlReferrer{field: f})
				}
			}
			continue
		}
		for _, n := range definitionRefs(it.def) {
			if n != it.def.Name {
				s.refBy[n] = append(s.refBy[n], gqlReferrer{name: it.def.Name})
			}
		}
	}
	return s
}

func isNode(d *ast.Definition) bool {
	for _, i := range d.Interfaces {
		if i == "Node" {
			return true
		}
	}
	return false
}

// special reports a name that always lives in the common file: federation
// machinery (`_Entity`, `join__Graph`).
func special(name string) bool {
	return strings.HasPrefix(name, "_") || strings.Contains(name, "__")
}

func definitionRefs(d *ast.Definition) []string {
	names := append([]string{}, d.Interfaces...)
	names = append(names, d.Types...)
	for _, f := range d.Fields {
		names = append(names, fieldTypeNames(f)...)
	}
	return names
}

var versionWord = regexp.MustCompile(`^[Vv][0-9]+$`)

// singular drops a plural ending, so `Users` and `Registries` match `User` and `Registry`.
func singular(w string) string {
	switch {
	case strings.HasSuffix(w, "ies") && len(w) > 4:
		return w[:len(w)-3] + "y"
	case strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && len(w) > 3:
		return w[:len(w)-1]
	}
	return w
}

func joinKey(w []string) string {
	var b strings.Builder
	for _, x := range w {
		b.WriteString(singular(strings.ToLower(x)))
	}
	return b.String()
}

func newGQLEntity(name string) gqlEntity {
	w := words(name)
	e := gqlEntity{name: name, keys: []string{joinKey(w)}}
	if n := len(w); n > 1 && versionWord.MatchString(w[n-1]) {
		e.keys = append(e.keys, joinKey(w[:n-1]))
	}
	return e
}

// matchEntity returns the entity whose key the words of name spell, starting
// at any word, so a verb in front (`CreateUserInput`) is skipped. The longest
// key wins, a key with the version before one without, then the earliest word.
func (s *gqlSplitter) matchEntity(name string) string {
	w := words(name)
	best, bestLen, bestFull := "", 0, false
	for i := range w {
		for _, e := range s.entities {
			for k, key := range e.keys {
				if !spells(w[i:], key) {
					continue
				}
				full := k == 0
				if len(key) > bestLen || (len(key) == bestLen && full && !bestFull) {
					best, bestLen, bestFull = e.name, len(key), full
				}
			}
		}
	}
	return best
}

// spells reports whether the leading words of w, joined, are key.
func spells(w []string, key string) bool {
	acc := ""
	for _, x := range w {
		acc += singular(strings.ToLower(x))
		if len(acc) >= len(key) {
			return acc == key
		}
	}
	return false
}

func (s *gqlSplitter) ownerOf(r gqlReferrer) (string, bool) {
	if r.field != nil {
		o, ok := s.fieldOwner[r.field]
		return o, ok
	}
	o, ok := s.owner[r.name]
	return o, ok
}

// refine assigns a type to the entity that alone references it, once every
// referrer has an owner. It reports whether anything changed.
func (s *gqlSplitter) refine() bool {
	changed := false
	for _, it := range s.items {
		name := it.def.Name
		if _, ok := s.owner[name]; ok || s.roots[name] {
			continue
		}
		owners := map[string]bool{}
		resolved := true
		for _, r := range s.refBy[name] {
			o, ok := s.ownerOf(r)
			if !ok {
				resolved = false
				break
			}
			owners[o] = true
		}
		if !resolved || len(owners) != 1 {
			continue
		}
		for o := range owners {
			s.owner[name] = o
		}
		changed = true
	}
	return changed
}

// returnOwner returns the entity of a root field's return type, or "".
func (s *gqlSplitter) returnOwner(f *ast.FieldDefinition) string {
	if o := s.owner[f.Type.Name()]; o != gqlCommon {
		return o
	}
	return ""
}

// fallbackOwner picks the entity of a root field whose return type has none:
// the one entity among its argument types, else the one in its name.
func (s *gqlSplitter) fallbackOwner(f *ast.FieldDefinition) string {
	args := map[string]bool{}
	for _, a := range f.Arguments {
		if o := s.owner[a.Type.Name()]; o != "" && o != gqlCommon {
			args[o] = true
		}
	}
	if len(args) == 1 {
		for o := range args {
			return o
		}
	}
	if o := s.matchEntity(f.Name); o != "" {
		return o
	}
	return gqlCommon
}

func (s *gqlSplitter) assign() {
	for _, it := range s.items {
		name := it.def.Name
		if s.roots[name] {
			continue
		}
		switch {
		case it.def.Kind == ast.Scalar || special(name):
			s.owner[name] = gqlCommon
		default:
			if o := s.matchEntity(name); o != "" {
				s.owner[name] = o
			}
		}
	}
	for _, f := range s.rootFields {
		if special(f.Name) {
			s.fieldOwner[f] = gqlCommon
		}
	}
	for {
		changed := false
		for _, f := range s.rootFields {
			if _, ok := s.fieldOwner[f]; ok {
				continue
			}
			if o := s.returnOwner(f); o != "" {
				s.fieldOwner[f] = o
				changed = true
			}
		}
		if s.refine() {
			changed = true
		}
		if !changed {
			break
		}
	}
	for {
		for _, f := range s.rootFields {
			if _, ok := s.fieldOwner[f]; !ok {
				s.fieldOwner[f] = s.fallbackOwner(f)
			}
		}
		if !s.refine() {
			break
		}
	}
	for _, it := range s.items {
		if _, ok := s.owner[it.def.Name]; !ok && !s.roots[it.def.Name] {
			s.owner[it.def.Name] = gqlCommon
		}
	}
}

// files builds one schema document per owner.
func (s *gqlSplitter) files(doc *ast.SchemaDocument) map[string]*ast.SchemaDocument {
	out := map[string]*ast.SchemaDocument{}
	file := func(owner string) *ast.SchemaDocument {
		if out[owner] == nil {
			out[owner] = &ast.SchemaDocument{}
		}
		return out[owner]
	}
	common := file(gqlCommon)
	common.Schema = doc.Schema
	common.SchemaExtension = doc.SchemaExtension
	common.Directives = doc.Directives
	common.DirectiveExtensions = doc.DirectiveExtensions
	for _, it := range s.items {
		d := it.def
		if !s.roots[d.Name] {
			f := file(s.owner[d.Name])
			if it.ext {
				f.Extensions = append(f.Extensions, d)
			} else {
				f.Definitions = append(f.Definitions, d)
			}
			continue
		}
		base := *d
		base.Fields = nil
		moved := map[string][]*ast.FieldDefinition{}
		var order []string
		for _, fd := range d.Fields {
			o := s.fieldOwner[fd]
			if o == gqlCommon {
				base.Fields = append(base.Fields, fd)
				continue
			}
			if moved[o] == nil {
				order = append(order, o)
			}
			moved[o] = append(moved[o], fd)
		}
		if !it.ext || len(base.Fields) > 0 {
			if it.ext {
				common.Extensions = append(common.Extensions, &base)
			} else {
				common.Definitions = append(common.Definitions, &base)
			}
		}
		for _, o := range order {
			f := file(o)
			f.Extensions = append(f.Extensions, &ast.Definition{Kind: d.Kind, Name: d.Name, Fields: moved[o]})
		}
	}
	return out
}

func fileName(owner string) string {
	return snake(owner) + gqlExt
}

func gqlSplit(root string) error {
	data, err := os.ReadFile(filepath.Join(root, gqlSnapshot))
	if err != nil {
		return err
	}
	doc, err := parseGQL(gqlSnapshot, data)
	if err != nil {
		return err
	}
	s := newGQLSplitter(doc)
	s.assign()
	files := s.files(doc)
	names := map[string]string{}
	for owner := range files {
		n := fileName(owner)
		if prev, dup := names[n]; dup {
			return fmt.Errorf("entities %s and %s share the file %s", prev, owner, n)
		}
		names[n] = owner
	}
	if _, clash := names[fileName(gqlCommon)]; !clash {
		return fmt.Errorf("no common file")
	}
	for owner := range files {
		if owner != gqlCommon && snake(owner) == gqlCommon {
			return fmt.Errorf("entity %s collides with the common file", owner)
		}
	}
	dir := filepath.Join(root, gqlDir)
	if err := removeGlob(filepath.Join(dir, "*"+gqlExt)); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for n, owner := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(formatFile(files[owner])), 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("graphql: %d files in %s\n", len(names), gqlDir)
	return nil
}

func removeGlob(pattern string) error {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return err
	}
	for _, m := range matches {
		if err := os.Remove(m); err != nil {
			return err
		}
	}
	return nil
}

// gqlMerge reads the split files into one document and reports the types
// that two files both define.
func gqlMerge(dir string) (*ast.SchemaDocument, []string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*"+gqlExt))
	if err != nil {
		return nil, nil, err
	}
	if len(paths) == 0 {
		return nil, nil, fmt.Errorf("no %s file in %s; run split", gqlExt, dir)
	}
	sort.Strings(paths)
	merged := &ast.SchemaDocument{}
	var problems []string
	defined := map[string]string{}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, nil, err
		}
		doc, err := parseGQL(filepath.Base(p), data)
		if err != nil {
			return nil, nil, err
		}
		for _, d := range doc.Definitions {
			if prev, dup := defined[d.Name]; dup {
				problems = append(problems, fmt.Sprintf("type %s is defined in %s and %s", d.Name, prev, filepath.Base(p)))
			}
			defined[d.Name] = filepath.Base(p)
		}
		merged.Schema = append(merged.Schema, doc.Schema...)
		merged.SchemaExtension = append(merged.SchemaExtension, doc.SchemaExtension...)
		merged.Directives = append(merged.Directives, doc.Directives...)
		merged.DirectiveExtensions = append(merged.DirectiveExtensions, doc.DirectiveExtensions...)
		merged.Definitions = append(merged.Definitions, doc.Definitions...)
		merged.Extensions = append(merged.Extensions, doc.Extensions...)
	}
	return merged, problems, nil
}

// canonicalGQL maps each element of the schema to its formatted text. The
// fields of an operation type, spread over the entity files, are folded into
// one and sorted by name, so the file order does not show.
func canonicalGQL(doc *ast.SchemaDocument) map[string]string {
	out := map[string]string{}
	put := func(key string, d *ast.SchemaDocument) {
		out[key] = formatGQL(d)
	}
	for i, sd := range doc.Schema {
		put(fmt.Sprintf("schema#%d", i), &ast.SchemaDocument{Schema: ast.SchemaDefinitionList{sd}})
	}
	for i, sd := range doc.SchemaExtension {
		put(fmt.Sprintf("extend schema#%d", i), &ast.SchemaDocument{SchemaExtension: ast.SchemaDefinitionList{sd}})
	}
	for _, d := range doc.Directives {
		put("directive @"+d.Name, &ast.SchemaDocument{Directives: ast.DirectiveDefinitionList{d}})
	}
	roots := gqlRoots(doc)
	rootDefs := map[string]*ast.Definition{}
	fold := func(d *ast.Definition) {
		r := rootDefs[d.Name]
		if r == nil {
			cp := *d
			cp.Fields = nil
			r = &cp
			rootDefs[d.Name] = r
		}
		r.Fields = append(r.Fields, d.Fields...)
	}
	for _, d := range doc.Definitions {
		if roots[d.Name] {
			fold(d)
			continue
		}
		put("type "+d.Name, &ast.SchemaDocument{Definitions: ast.DefinitionList{d}})
	}
	extTexts := map[string][]string{}
	for _, d := range doc.Extensions {
		if roots[d.Name] {
			fold(d)
			continue
		}
		extTexts[d.Name] = append(extTexts[d.Name], formatGQL(&ast.SchemaDocument{Extensions: ast.DefinitionList{d}}))
	}
	for n, d := range rootDefs {
		sort.SliceStable(d.Fields, func(i, j int) bool { return d.Fields[i].Name < d.Fields[j].Name })
		put("type "+n, &ast.SchemaDocument{Definitions: ast.DefinitionList{d}})
	}
	for n, texts := range extTexts {
		sort.Strings(texts)
		for i, t := range texts {
			out[fmt.Sprintf("extend %s#%d", n, i)] = t
		}
	}
	return out
}

func gqlCheck(root string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(root, gqlSnapshot))
	if err != nil {
		return nil, err
	}
	snapshot, err := parseGQL(gqlSnapshot, data)
	if err != nil {
		return nil, err
	}
	merged, problems, err := gqlMerge(filepath.Join(root, gqlDir))
	if err != nil {
		return nil, err
	}
	return append(problems, diffTexts("graphql", canonicalGQL(snapshot), canonicalGQL(merged))...), nil
}
