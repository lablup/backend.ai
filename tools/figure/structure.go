package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/manager/roleseed"
	"github.com/lablup/backend.ai/tools/internal/migration"
)

// formatVersion is the version of the JSON that `figure structure` prints.
const formatVersion = 1

// summaryFile is the figure of the groups. Its boxes repeat those of the other figures, so
// it adds only what no other figure has.
const summaryFile = "overview.yaml"

// kindEntity is the kind of a box without one.
const kindEntity = "entity"

// structure is the JSON of the entities, the relations, the operations and the roles.
type structure struct {
	FormatVersion int            `json:"format_version"`
	Commit        string         `json:"commit"`
	Groups        []string       `json:"groups"`
	Entities      []entityEntry  `json:"entities"`
	Relations     []relation     `json:"relations"`
	Operations    []operation    `json:"operations"`
	Roles         []role         `json:"roles"`
	Unclassified  []unclassified `json:"unclassified"`
}

type entityEntry struct {
	Name   string   `json:"name"`
	Group  string   `json:"group"`
	Kind   string   `json:"kind"`
	NameKO string   `json:"name_ko"`
	NameEN string   `json:"name_en"`
	Tables []string `json:"tables"`
}

// relation is a foreign key from a table of one entity to a table of another, or to the same
// table.
type relation struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Column   string `json:"column"`
	Required bool   `json:"required"`
}

type operation struct {
	API         string   `json:"api"`
	Name        string   `json:"name"`
	Entity      string   `json:"entity"`
	Action      string   `json:"action"`
	Permissions []string `json:"permissions"`
	Status      string   `json:"status"`
	Reason      string   `json:"reason"`
	// Requirements has one entry for each of Permissions, in the same order.
	Requirements []requirement `json:"requirements"`
}

type role struct {
	Role   string `json:"role"`
	Entity string `json:"entity"`
	Bits   uint16 `json:"bits"`
}

type unclassified struct {
	Source string `json:"source"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// dataFile is one loaded data file.
type dataFile struct {
	name   string
	figure *figure
}

// drawnEntity is one box of all the figures, joined by its id.
type drawnEntity struct {
	box
	group string
	types []string
}

// runStructure prints the structure of the repository as JSON.
func runStructure(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("figure structure", flag.ContinueOnError)
	root := fs.String("root", ".", "repository root")
	dir := fs.String("dir", "docs/architecture", "directory of the data files, from the root")
	if err := fs.Parse(args); err != nil {
		return err
	}
	paths, err := filepath.Glob(filepath.Join(*root, *dir, "*.yaml"))
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return fmt.Errorf("no data file in %s", *dir)
	}
	var files []dataFile
	for _, path := range paths {
		f, err := loadFigure(path)
		if err != nil {
			return err
		}
		files = append(files, dataFile{name: filepath.Base(path), figure: f})
	}
	s, err := readStructure(*root, filepath.Join(*root, *dir), files)
	if err != nil {
		return err
	}
	presets, err := roleseed.Read(filepath.Join(*root, rolePresetSeeds))
	if err != nil {
		return err
	}
	addRoles(&s, presets)
	if err := addPermissions(*root, s.Operations); err != nil {
		return err
	}
	head, err := exec.CommandContext(context.Background(), "git", "-C", *root, "rev-parse", "HEAD").Output()
	if err != nil {
		return fmt.Errorf("read the commit: %w", err)
	}
	s.Commit = strings.TrimSpace(string(head))
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(s)
}

// readStructure reads the migrations and the schemas of the repository and joins them with the
// data files of the directory.
func readStructure(root, dir string, files []dataFile) (structure, error) {
	migrations := os.DirFS(filepath.Join(root, "migrations"))
	tables, err := migration.ParseTables(migrations)
	if err != nil {
		return structure{}, err
	}
	constraints, err := migration.ParseConstraints(migrations)
	if err != nil {
		return structure{}, err
	}
	ops, err := readOperations(root)
	if err != nil {
		return structure{}, err
	}
	defs, err := loadDefinitions(dir)
	if err != nil {
		return structure{}, err
	}
	return buildStructure(sources{files: files, tables: tables, constraints: constraints, ops: ops, defs: defs})
}

// sources is what the structure is built from.
type sources struct {
	files       []dataFile
	tables      migration.Tables
	constraints *migration.Constraints
	ops         []apiOperation
	defs        definitions
}

// buildStructure makes the structure, without the commit. A box that names a table the
// migrations do not have, or that has no table and is not planned, is an error, and so is a
// wrong entry of the operations.
func buildStructure(src sources) (structure, error) {
	s := structure{
		FormatVersion: formatVersion,
		Groups:        []string{},
		Entities:      []entityEntry{},
		Relations:     []relation{},
		Operations:    []operation{},
		Roles:         []role{},
		Unclassified:  []unclassified{},
	}
	var problems []error
	owner := make(map[string]string)
	names := make(map[string]bool)
	entityTypes := permission.DeclaredEntityTypes()
	types := make(map[string][]string)
	for _, d := range drawnEntities(src.files) {
		own, err := d.tablesIn(src.tables)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		kind := cmp.Or(d.Kind, kindEntity)
		name := d.ID
		if kind == kindEntity {
			// The name is the entity type of the code, when it has one.
			candidates := append([]string{d.ID}, own...)
			if len(d.types) > 0 {
				// The type goes first: the id of a box may be the name of another entity.
				candidates = append([]string{snake(d.types[0])}, candidates...)
			}
			if i := slices.IndexFunc(candidates, func(c string) bool { return slices.Contains(entityTypes, c) }); i >= 0 {
				name = candidates[i]
			}
		}
		if names[name] {
			problems = append(problems, fmt.Errorf("two boxes are the entity %s", name))
		}
		names[name] = true
		types[name] = d.types
		for _, t := range own {
			if o, ok := owner[t]; ok {
				problems = append(problems, fmt.Errorf("the table %s is in %s and in %s", t, o, name))
			}
			owner[t] = name
		}
		s.Groups = append(s.Groups, d.group)
		s.Entities = append(s.Entities, entityEntry{
			Name: name, Group: d.group, Kind: kind, NameKO: d.Label.KO, NameEN: d.Label.EN, Tables: own,
		})
	}
	if err := errors.Join(problems...); err != nil {
		return structure{}, err
	}
	slices.Sort(s.Groups)
	s.Groups = slices.Compact(s.Groups)
	slices.SortFunc(s.Entities, func(a, b entityEntry) int { return strings.Compare(a.Name, b.Name) })
	s.Relations = relations(owner, src.constraints)
	for table := range src.tables {
		if _, ok := owner[table]; !ok {
			s.Unclassified = append(s.Unclassified, unclassified{
				Source: "table", Name: table, Reason: "no box of the data files has the table",
			})
		}
	}
	ops, err := classifyOperations(types, src.ops, src.defs)
	if err != nil {
		return structure{}, err
	}
	s.Operations = ops.operations
	s.Unclassified = append(s.Unclassified, ops.rest...)
	sortUnclassified(s.Unclassified)
	return s, nil
}

// sortUnclassified orders by source, then name.
func sortUnclassified(list []unclassified) {
	slices.SortFunc(list, func(a, b unclassified) int {
		return cmp.Or(strings.Compare(a.Source, b.Source), strings.Compare(a.Name, b.Name))
	})
}

// relations are the foreign keys between the tables of the entities. A key between two tables
// of one entity joins its parts and is left out. A relation is required when every key that
// makes it has a NOT NULL column.
func relations(owner map[string]string, constraints *migration.Constraints) []relation {
	required := make(map[relation]bool)
	for _, fk := range constraints.ForeignKeys {
		from, to := owner[fk.Table], owner[fk.RefTable]
		if from == "" || to == "" || (from == to && fk.Table != fk.RefTable) {
			continue
		}
		key := relation{From: from, To: to, Column: fk.Column}
		before, seen := required[key]
		required[key] = constraints.NotNull[fk.Table][fk.Column] && (before || !seen)
	}
	out := make([]relation, 0, len(required))
	for r, notNull := range required {
		r.Required = notNull
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b relation) int {
		return cmp.Or(strings.Compare(a.From, b.From), strings.Compare(a.To, b.To), strings.Compare(a.Column, b.Column))
	})
	return out
}

// drawnEntities joins the boxes of the figures by id, the summary figure last. A box of the
// summary whose types other boxes have is one that sums them up, and is left out.
func drawnEntities(files []dataFile) []*drawnEntity {
	ordered := slices.Clone(files)
	slices.SortStableFunc(ordered, func(a, b dataFile) int {
		return cmp.Or(compareBool(a.name == summaryFile, b.name == summaryFile), strings.Compare(a.name, b.name))
	})
	var out []*drawnEntity
	byID := make(map[string]*drawnEntity)
	claimed := make(map[string]bool)
	for _, file := range ordered {
		summary := file.name == summaryFile
		for _, p := range file.figure.Panels {
			for _, b := range p.Boxes {
				var types []string
				if b.Type != "" {
					types = append([]string{b.Type}, b.With...)
				}
				d, ok := byID[b.ID]
				switch {
				case !ok && summary && len(types) > 0 && !slices.ContainsFunc(types, func(t string) bool { return !claimed[t] }):
					continue
				case !ok:
					d = &drawnEntity{box: b, group: p.Group, types: types}
					byID[b.ID] = d
					out = append(out, d)
				case len(d.types) == 0 || !summary:
					d.types = append(d.types, slices.DeleteFunc(types, func(t string) bool { return slices.Contains(d.types, t) })...)
					if d.Tables == nil {
						d.Tables = b.Tables
					}
					if d.State == statePlanned {
						d.State = b.State
					}
				}
				for _, t := range d.types {
					claimed[t] = true
				}
			}
		}
	}
	return out
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}

// tablesIn returns the tables of the entity, sorted: those the box names, or else the one of
// each of its types.
func (d *drawnEntity) tablesIn(tables migration.Tables) ([]string, error) {
	out := []string{}
	var problems []error
	switch {
	case d.Tables != nil:
		for _, t := range d.Tables {
			if _, ok := tables[t]; !ok {
				problems = append(problems, fmt.Errorf("%s: the migrations have no table %s", d.ID, t))
			}
			out = append(out, t)
		}
	default:
		for _, typ := range d.types {
			name := snake(typ)
			candidates := []string{plural(name), name, name + "_relations"}
			i := slices.IndexFunc(candidates, func(c string) bool { _, ok := tables[c]; return ok })
			switch {
			case i >= 0:
				out = append(out, candidates[i])
			case d.State != statePlanned:
				problems = append(problems, fmt.Errorf("%s: no table %s for the type %s: list the tables of the box", d.ID, plural(name), typ))
			}
		}
		if len(d.types) == 0 && d.State != statePlanned {
			problems = append(problems, fmt.Errorf("%s: has no type: list the tables of the box", d.ID))
		}
	}
	slices.Sort(out)
	return slices.Compact(out), errors.Join(problems...)
}

// snake turns the name of a GraphQL type into snake case. VFolder is one word.
func snake(name string) string {
	runes := []rune(strings.ReplaceAll(name, "VFolder", "Vfolder"))
	var out strings.Builder
	for i, r := range runes {
		if i > 0 && unicode.IsUpper(r) && (!unicode.IsUpper(runes[i-1]) || (i+1 < len(runes) && unicode.IsLower(runes[i+1]))) {
			out.WriteByte('_')
		}
		out.WriteRune(unicode.ToLower(r))
	}
	return out.String()
}

func plural(name string) string {
	if stem, ok := strings.CutSuffix(name, "y"); ok && stem != "" && !strings.ContainsAny(stem[len(stem)-1:], "aeiou") {
		return stem + "ies"
	}
	if strings.HasSuffix(name, "s") || strings.HasSuffix(name, "x") || strings.HasSuffix(name, "ch") {
		return name + "es"
	}
	return name + "s"
}
