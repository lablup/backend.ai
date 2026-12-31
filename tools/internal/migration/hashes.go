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

// hashes links the objects by name and computes the values.
func (h *history) hashes() *Hashes {
	h.link()
	reads, unknown := map[objectID]map[string]bool{}, map[objectID]bool{}
	for id := range h.objects {
		reads[id], unknown[id] = h.reads(id)
	}
	related := map[objectID][]objectID{}
	reached := map[objectID]bool{}
	for id := range h.objects {
		if id.kind != kindTable {
			continue
		}
		related[id] = h.related(id, reads)
		for _, used := range related[id] {
			reached[used] = true
		}
	}
	// A change of a function no table reaches, or of one that reads unknown tables, would
	// otherwise leave every value as it is.
	for id := range h.objects {
		if id.kind == kindFunction && (unknown[id] || !reached[id]) {
			for _, used := range h.closure(id) {
				h.all = append(h.all, h.objects[used].stmts...)
			}
		}
	}
	slices.Sort(h.all)
	h.all = slices.Compact(h.all)

	out := &Hashes{Tables: map[string]string{}, Functions: map[string]Function{}}
	for _, i := range h.all {
		out.AllTables = append(out.AllTables, h.statements[i])
	}
	whole := make([]int, len(h.statements))
	for i := range whole {
		whole[i] = i
	}
	out.Schema = h.sum(whole)
	for id, object := range h.objects {
		switch {
		case id.kind == kindTable && object.live:
			stmts := slices.Clone(h.all)
			for _, used := range related[id] {
				stmts = append(stmts, h.objects[used].stmts...)
			}
			slices.Sort(stmts)
			out.Tables[id.name] = h.sum(slices.Compact(stmts))
		case id.kind == kindFunction && object.live:
			out.Functions[id.name] = Function{All: unknown[id], Tables: h.liveTables(reads[id])}
		}
	}
	return out
}

// link records as used every function, view, type and sequence a function or a view names.
func (h *history) link() {
	for id, object := range h.objects {
		for name := range object.mentions {
			for _, kind := range []objectKind{kindFunction, kindView, kindType, kindSequence} {
				if used := (objectID{kind, name}); used != id && h.objects[used] != nil {
					object.uses[used] = true
				}
			}
		}
	}
}

// closure returns the object and everything it uses.
func (h *history) closure(from ...objectID) []objectID {
	seen := map[objectID]bool{}
	var out []objectID
	for len(from) > 0 {
		id := from[0]
		from = from[1:]
		if object := h.objects[id]; object != nil && !seen[id] {
			seen[id] = true
			out = append(out, id)
			from = slices.AppendSeq(from, maps.Keys(object.uses))
		}
	}
	return out
}

// reads returns the tables a function or a view reads, through what it uses too, and whether
// they cannot be decided.
func (h *history) reads(id objectID) (map[string]bool, bool) {
	out, unknown := map[string]bool{}, false
	if id.kind == kindTable {
		return out, false
	}
	for _, used := range h.closure(id) {
		if used.kind == kindTable {
			continue
		}
		unknown = unknown || h.objects[used].unknown
		for name := range h.objects[used].mentions {
			for _, table := range h.namesOf(name) {
				out[table] = true
			}
		}
	}
	return out, unknown
}

// related returns the table, the objects that read it and what those use.
func (h *history) related(table objectID, reads map[objectID]map[string]bool) []objectID {
	from := []objectID{table}
	for id := range h.objects {
		if reads[id][table.name] {
			from = append(from, id)
		}
	}
	return h.closure(from...)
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

func (h *history) sum(stmts []int) string {
	var text strings.Builder
	for _, i := range stmts {
		text.WriteString(h.statements[i].SQL)
		text.WriteByte('\n')
	}
	sum := sha256.Sum256([]byte(text.String()))
	return hex.EncodeToString(sum[:])
}
