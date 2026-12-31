package migration

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"maps"
	"slices"
	"strings"
)

// Hashes is a hash of the definition of every table and of the whole schema.
type Hashes struct {
	Schema    string
	Tables    map[string]string   // table -> hash
	Functions map[string]Function // function -> what its body reads
	// AllTables is the statements that change the value of every table, because their tables
	// cannot be decided.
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

// ParseHashes applies the Up section of every `*.sql` file of fsys, in name order. The value
// of a table covers the statements on it, on the foreign keys to it and on the functions,
// types, sequences and views it uses or that read it. DML does not change a value.
func ParseHashes(fsys fs.FS) (*Hashes, error) {
	h := newHistory()
	err := upFiles(fsys, h.file)
	if err != nil {
		return nil, err
	}
	return h.hashes(), nil
}

// hashes computes the values from the collected statements.
func (h *history) hashes() *Hashes {
	out := &Hashes{Tables: map[string]string{}, Functions: map[string]Function{}}
	for _, i := range h.all {
		out.AllTables = append(out.AllTables, h.statements[i])
	}
	whole := make([]int, len(h.statements))
	for i := range whole {
		whole[i] = i
	}
	out.Schema = h.sum(whole)

	reads := map[objectID]map[string]bool{}
	for id := range h.objects {
		reads[id] = h.reads(id, map[objectID]bool{})
	}
	for id, object := range h.objects {
		switch {
		case id.kind == kindTable && object.live:
			out.Tables[id.name] = h.sum(h.related(id, reads))
		case id.kind == kindFunction && object.live:
			out.Functions[id.name] = Function{All: object.unknown, Tables: h.liveTables(reads[id])}
		}
	}
	return out
}

// reads returns the tables a function or a view reads, through what it uses too.
func (h *history) reads(id objectID, seen map[objectID]bool) map[string]bool {
	out := map[string]bool{}
	object := h.objects[id]
	if object == nil || seen[id] || id.kind == kindTable {
		return out
	}
	seen[id] = true
	for name := range object.mentions {
		for _, table := range h.namesOf(name) {
			out[table] = true
		}
	}
	for used := range object.uses {
		maps.Copy(out, h.reads(used, seen))
	}
	return out
}

// namesOf returns the tables a name may stand for: the table of the name and the ones it was
// renamed to.
func (h *history) namesOf(name string) []string {
	var out []string
	seen := map[string]bool{}
	for name != "" && !seen[name] {
		seen[name] = true
		if h.objects[objectID{kindTable, name}] != nil {
			out = append(out, name)
		}
		name = h.renamed[name]
	}
	return out
}

func (h *history) liveTables(tables map[string]bool) []string {
	var out []string
	for name := range tables {
		if h.objects[objectID{kindTable, name}].live {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// related returns the statements of the table, of the objects that read it and of what those
// use, with the statements of every table, in the order of the migrations.
func (h *history) related(table objectID, reads map[objectID]map[string]bool) []int {
	queue := []objectID{table}
	for id := range h.objects {
		if reads[id][table.name] {
			queue = append(queue, id)
		}
	}
	seen := map[objectID]bool{}
	stmts := slices.Clone(h.all)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		object := h.objects[id]
		if object == nil || seen[id] {
			continue
		}
		seen[id] = true
		stmts = append(stmts, object.stmts...)
		queue = slices.AppendSeq(queue, maps.Keys(object.uses))
	}
	slices.Sort(stmts)
	return slices.Compact(stmts)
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
