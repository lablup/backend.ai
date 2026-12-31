package migration

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// Hashes is a hash of the definition of every table and of the whole schema.
type Hashes struct {
	Schema    string
	Tables    map[string]string   // table -> hash
	Functions map[string]Function // function -> what its body reads
	// AllTables is the statements that change the value of every table.
	AllTables []Statement
}

// Function is the tables a function reads. All is set when they cannot be decided.
type Function struct {
	All    bool
	Tables []string
}

// Statement is a statement of a migration file, without its comments.
type Statement struct {
	File, SQL string
}

// hashedTable is the statements of a table, a dropped one included.
type hashedTable struct {
	stmts     []int
	live      bool
	checks    map[string]bool // the named constraints that are not a foreign key
	untracked bool            // a foreign key Constraints does not record
}

type hashedFunction struct {
	words      []string // the names in the statements that made it
	arguments  string   // the input argument types of the last CREATE
	temporary  bool     // made in pg_temp
	overloaded bool     // made with other argument types or in pg_temp too, so a DROP may leave one
	unknown    bool
}

type history struct {
	statements []Statement
	all        []int // the statements that change every table
	tables     map[string]*hashedTable
	indexes    map[string]string // index -> table
	// functions is keyed by functionName, and others is in lower case: both are matched
	// with the words of a statement.
	functions map[string]*hashedFunction
	others    map[string]bool // relations with no hash and old table names: naming one reads unknown tables
	temp      map[string]bool // the temporary tables of the current file
	fks       Constraints
	words     []string // the names in the current statement
}

// ParseHashes applies the Up section of every `*.sql` file of fsys, in name order. A statement
// that is on one table belongs to it, and one that adds or drops a foreign key to the parent
// too. DML that names no function a migration made, SET and DDL on a temporary object change
// nothing. Every other statement changes every table.
//
// It fails on two things whose names it cannot tell apart: a table, view or function made or
// changed in a schema other than public and pg_temp, and a migration that has a temporary
// relation with the name of a lasting one.
//
// Not followed: a foreign key added inside a DO block, so dropping its column or its table
// later does not change the parent; and a function that runs DDL, called by
// CREATE TEMP TABLE ... AS SELECT.
func ParseHashes(fsys fs.FS) (*Hashes, error) {
	h := &history{
		tables: map[string]*hashedTable{}, indexes: map[string]string{},
		functions: map[string]*hashedFunction{}, others: map[string]bool{},
		fks: Constraints{NotNull: map[string]map[string]bool{}},
	}
	if err := upFiles(fsys, h.file); err != nil {
		return nil, err
	}
	return h.hashes(), nil
}

func (h *history) file(file upFile) error {
	h.temp = map[string]bool{}
	for _, raw := range file.stmts {
		start, end := int(raw.GetStmtLocation()), len(file.src)
		if raw.GetStmtLen() > 0 {
			end = start + int(raw.GetStmtLen())
		}
		stmt, err := scan(file.src[start:end])
		if err != nil {
			return err
		}
		h.words = stmt.names
		if schema := foreignSchema(raw.GetStmt()); schema != "" {
			return fmt.Errorf("a table, view or function of schema %q is not followed, make it in public: %s", schema, stmt.text)
		}
		h.statements = append(h.statements, Statement{File: file.name, SQL: stmt.text})
		if h.apply(raw.GetStmt()) {
			h.fks.apply(raw.GetStmt())
		} else {
			h.statements = h.statements[:len(h.statements)-1]
		}
	}
	return h.distinctTemporary()
}

// distinctTemporary fails when a temporary relation of the file has the name of a lasting one.
func (h *history) distinctTemporary() error {
	for _, name := range slices.Sorted(maps.Keys(h.temp)) {
		if h.tables[name] != nil || h.others[strings.ToLower(name)] {
			return fmt.Errorf("temporary relation %q has the name of a lasting relation, rename the temporary one", name)
		}
	}
	return nil
}

func (h *history) hashes() *Hashes {
	out := &Hashes{Tables: map[string]string{}, Functions: map[string]Function{}}
	slices.Sort(h.all)
	h.all = slices.Compact(h.all)
	for _, i := range h.all {
		out.AllTables = append(out.AllTables, h.statements[i])
	}
	whole := make([]int, len(h.statements))
	for i := range whole {
		whole[i] = i
	}
	out.Schema = h.sum(whole)
	for name, table := range h.tables {
		if table.live {
			stmts := slices.Concat(h.all, table.stmts)
			slices.Sort(stmts)
			out.Tables[name] = h.sum(slices.Compact(stmts))
		}
	}
	for name, function := range h.functions {
		if !function.temporary {
			out.Functions[name] = h.reads(name, function, out.Tables)
		}
	}
	return out
}

// reads returns the live tables the words of a function name. One that runs EXECUTE, or names
// a function, a view or an old table name, reads tables that cannot be decided.
func (h *history) reads(name string, function *hashedFunction, live map[string]string) Function {
	tables := map[string]bool{}
	for _, word := range function.words {
		if word == "execute" || word != name && h.functions[word] != nil || h.others[word] {
			return Function{All: true}
		}
		if _, ok := live[word]; ok {
			tables[word] = true
		}
	}
	if function.unknown {
		return Function{All: true}
	}
	return Function{Tables: slices.Sorted(maps.Keys(tables))}
}

func (h *history) sum(stmts []int) string {
	var text strings.Builder
	for _, i := range stmts {
		text.WriteString(h.statements[i].SQL)
		text.WriteByte('\n')
	}
	sum := sha256.Sum256([]byte(text.String()))
	return hex.EncodeToString(sum[:])
}

// parents returns the parents of the foreign keys of the table that match selects.
func (h *history) parents(table string, match func(ForeignKey) bool) []string {
	var out []string
	for _, fk := range h.fks.ForeignKeys {
		if fk.Table == table && match(fk) {
			out = append(out, fk.RefTable)
		}
	}
	return out
}

// on adds the current statement to the table, or to every table when there is none.
func (h *history) on(name string) bool {
	table := h.tables[name]
	if table == nil || !table.live {
		return h.every()
	}
	table.stmts = append(table.stmts, len(h.statements)-1)
	return true
}

func (h *history) every() bool {
	h.all = append(h.all, len(h.statements)-1)
	return true
}

// functionName is the name a call is matched by: without the schema, in lower case.
func functionName(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	return strings.ToLower(parts[len(parts)-1])
}

// other records a relation that has no hash of its own.
func (h *history) other(name string) {
	h.others[strings.ToLower(name)] = true
}

func (h *history) temporary(rel *pg.RangeVar) bool {
	return rel.GetSchemaname() == "pg_temp" || rel.GetRelpersistence() == "t" ||
		rel.GetSchemaname() == "" && h.temp[rel.GetRelname()]
}
