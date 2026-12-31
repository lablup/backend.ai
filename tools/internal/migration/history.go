package migration

import (
	"fmt"
	"slices"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
)

type objectKind int

const (
	kindTable objectKind = iota
	kindFunction
	kindType
	kindSequence
	kindView
)

type objectID struct {
	kind objectKind
	name string
}

// object is a table, or something a table depends on.
type object struct {
	stmts    []int
	uses     map[objectID]bool
	mentions map[string]bool // the names a function or a view may read
	unknown  bool            // the function reads tables that cannot be decided
	live     bool
	fks      []foreignKey
	checks   map[string]bool // the named constraints that are not a foreign key
	// the argument types of a function
	signature string
}

// foreignKey is a foreign key of a table. name and columns are empty where the statement
// leaves them out.
type foreignKey struct {
	name    string
	columns []string
	parent  string
}

// history is the statements of the migrations and the objects each one belongs to.
type history struct {
	statements []Statement
	all        []int // the statements that change every table
	objects    map[objectID]*object
	indexes    map[string]string // index -> table
	renamed    map[string]string // old table name -> new name
	temp       map[string]bool   // the temporary objects of the current file
	routines   map[string]routine
	err        error // a statement of a form that is not supported
}

func newHistory() *history {
	return &history{
		objects: map[objectID]*object{}, indexes: map[string]string{}, renamed: map[string]string{},
		routines: map[string]routine{},
	}
}

// statement is a statement being applied: its index, its text in the file and what it refers to.
type statement struct {
	index int
	src   string
	text  string
	toks  []sqlToken
	refs  refs
}

func (h *history) file(file upFile) error {
	h.temp = map[string]bool{}
	for _, raw := range file.stmts {
		start, end := int(raw.GetStmtLocation()), len(file.src)
		if raw.GetStmtLen() > 0 {
			end = start + int(raw.GetStmtLen())
		}
		src := file.src[start:end]
		text, err := canonical(src)
		if err != nil {
			return err
		}
		toks, err := tokens(src)
		if err != nil {
			return err
		}
		s := &statement{index: len(h.statements), src: src, text: text, toks: toks}
		s.refs.walk(raw.GetStmt().ProtoReflect())
		h.statements = append(h.statements, Statement{File: file.name, SQL: text})
		if !h.apply(raw.GetStmt(), s) {
			// Not DDL, or DDL on a temporary object: it is not part of the schema.
			h.statements = h.statements[:s.index]
		}
		if h.err != nil && len(toks) > 0 {
			line := 1 + strings.Count(file.src[:start+strings.Index(src, toks[0].text)], "\n")
			return fmt.Errorf("line %d: %w", line, h.err)
		}
	}
	return nil
}

// unsupported fails the parse: a statement of this form may leave a value unchanged.
func (h *history) unsupported(form string) bool {
	h.err = fmt.Errorf("%s is not supported by the table hashes (tools/internal/migration)", form)
	return true
}

// get returns the object, made when it is new.
func (h *history) get(id objectID) *object {
	o := h.objects[id]
	if o == nil {
		o = &object{uses: map[objectID]bool{}, mentions: map[string]bool{}, checks: map[string]bool{}}
		h.objects[id] = o
	}
	return o
}

// exists reports whether the object was created and not dropped.
func (h *history) exists(id objectID) bool {
	return h.objects[id] != nil && h.objects[id].live
}

func (h *history) add(id objectID, s *statement) {
	o := h.get(id)
	if len(o.stmts) == 0 || o.stmts[len(o.stmts)-1] != s.index {
		o.stmts = append(o.stmts, s.index)
	}
}

// every records a statement whose tables cannot be decided.
func (h *history) every(s *statement) bool {
	h.all = append(h.all, s.index)
	return true
}

// depend records what the statement refers to as used by the object.
func (h *history) depend(id objectID, s *statement) {
	o := h.get(id)
	use := func(kind objectKind, names []string) {
		for _, name := range names {
			used := objectID{kind, name}
			if used != id && h.objects[used] != nil {
				o.uses[used] = true
			}
		}
	}
	use(kindType, s.refs.types)
	use(kindFunction, s.refs.functions)
	use(kindSequence, s.refs.sequences)
}

// temporary reports whether the relation is a temporary one.
func (h *history) temporary(rel *pg.RangeVar) bool {
	return rel.GetSchemaname() == "pg_temp" || rel.GetRelpersistence() == "t" ||
		rel.GetSchemaname() == "" && h.temp[rel.GetRelname()]
}

// relation adds the statement to the table, view or sequence, or to the table of the index of
// that name. It reports whether there is one.
func (h *history) relation(rel *pg.RangeVar, s *statement) bool {
	name, ok := tableName(rel)
	if !ok {
		return false
	}
	for _, kind := range []objectKind{kindTable, kindView, kindSequence} {
		id := objectID{kind, name}
		if h.exists(id) {
			h.add(id, s)
			h.depend(id, s)
			return true
		}
	}
	if table, ok := h.indexes[name]; ok {
		h.add(objectID{kindTable, table}, s)
		return true
	}
	return false
}

// referenced adds the statement to every relation it refers to. It reports false when one is
// not known.
func (h *history) referenced(s *statement) bool {
	found := false
	for _, rel := range s.refs.relations {
		if h.temporary(rel) {
			continue
		}
		if !h.relation(rel, s) {
			return false
		}
		found = true
	}
	return found
}

// removeKeys drops the foreign keys of the table that gone selects and adds the statement to
// their parents.
func (h *history) removeKeys(table string, s *statement, gone func(foreignKey) bool) {
	o := h.get(objectID{kindTable, table})
	o.fks = slices.DeleteFunc(o.fks, func(fk foreignKey) bool {
		if !gone(fk) {
			return false
		}
		h.add(objectID{kindTable, fk.parent}, s)
		return true
	})
}

// children returns the tables with a foreign key to the table.
func (h *history) children(table string) []string {
	var out []string
	for id, o := range h.objects {
		if id.kind == kindTable && slices.ContainsFunc(o.fks, func(fk foreignKey) bool { return fk.parent == table }) {
			out = append(out, id.name)
		}
	}
	slices.Sort(out)
	return out
}

// cascade removes the foreign keys to the table and adds the statement to their tables.
func (h *history) cascade(table string, s *statement) {
	for _, child := range h.children(table) {
		h.add(objectID{kindTable, child}, s)
		o := h.get(objectID{kindTable, child})
		o.fks = slices.DeleteFunc(o.fks, func(fk foreignKey) bool { return fk.parent == table })
	}
}
