package main

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// schema is what the check reads of the GraphQL schema: the names of the fields of each object
// type and of the values of each enum. A type that implements Node has nodeMark too.
type schema map[string]map[string]bool

const nodeMark = "implements Node"

// reference is a field of a type that holds the id of another type.
type reference struct{ from, field, to string }

// references are the fields of a type that hold one object of another type, and the fields XId of a
// type that has no field X.
func references(doc *ast.SchemaDocument, s schema) []reference {
	var out []reference
	types := make(map[string]string, len(s))
	for name := range s {
		types[strings.ToLower(name)] = name
	}
	for _, d := range slices.Concat(doc.Definitions, doc.Extensions) {
		if d.Kind != ast.Object {
			continue
		}
		for _, f := range d.Fields {
			to := f.Type.Name()
			if x, ok := strings.CutSuffix(f.Name, "Id"); ok && !s[d.Name][x] {
				to = types[strings.ToLower(x)]
			}
			if f.Type.Elem == nil && to != "" {
				out = append(out, reference{from: d.Name, field: f.Name, to: to})
			}
		}
	}
	return out
}

// groups returns a problem for each type drawn in two groups or in two ways, for each reference that a group may
// not have and no exception names, and for each exception that is not needed.
func groups(figures []*figure, refs []reference) []string {
	var out []string
	of := make(map[string]string)
	drawn := make(map[string]box)
	known := make(map[[2]string]bool)
	for _, f := range figures {
		for _, e := range f.Exceptions {
			known[[2]string{e.Type, e.Field}] = false
		}
		for _, p := range f.Panels {
			for _, b := range p.Boxes {
				if o, ok := drawn[b.Type]; ok && b.Type != "" && (o.State != b.State || o.Kind != b.Kind) {
					out = append(out, fmt.Sprintf("%s: the type %s has another state or kind in another box", b.ID, b.Type))
				}
				drawn[b.Type] = b
				for _, t := range append([]string{b.Type}, b.With...) {
					if g, ok := of[t]; ok && t != "" && g != p.Group {
						out = append(out, fmt.Sprintf("%s: the type %s is in the groups %s and %s", b.ID, t, g, p.Group))
					}
					of[t] = p.Group
				}
			}
		}
	}
	for _, r := range refs {
		from, to := of[r.from], of[r.to]
		if from == "" || to == "" || mayUse(from, to) {
			continue
		}
		key := [2]string{r.from, r.field}
		if _, ok := known[key]; !ok {
			out = append(out, fmt.Sprintf("%s.%s: the group %s may not depend on %s: settle it in a BEP, then add an exception", r.from, r.field, from, to))
		}
		known[key] = true
	}
	for key, used := range known {
		if !used {
			out = append(out, fmt.Sprintf("%s.%s: the exception is not needed", key[0], key[1]))
		}
	}
	slices.Sort(out)
	return out
}

func mayUse(from, to string) bool {
	uses, _ := groupUses(from)
	return from == to || slices.Contains(uses, to)
}

// undrawn returns a problem for each Node type that no figure has.
func (s schema) undrawn(figures []*figure) []string {
	drawn := make(map[string]bool)
	for _, f := range figures {
		for _, p := range f.Panels {
			for _, b := range p.Boxes {
				for _, t := range append([]string{b.Type}, b.With...) {
					drawn[t] = true
				}
			}
		}
	}
	var out []string
	for t, names := range s {
		if names[nodeMark] && !drawn[t] {
			out = append(out, "no figure has the type "+t)
		}
	}
	slices.Sort(out)
	return out
}

// loaded is the schema and the references of its types.
type loaded struct {
	schema schema
	refs   []reference
}

func loadSchema(path string) (loaded, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return loaded{}, err
	}
	doc, err := parser.ParseSchema(&ast.Source{Name: path, Input: string(raw)})
	if err != nil {
		return loaded{}, err
	}
	out := make(schema)
	for _, d := range slices.Concat(doc.Definitions, doc.Extensions) {
		names := out[d.Name]
		if names == nil {
			names = make(map[string]bool)
			out[d.Name] = names
		}
		if slices.Contains(d.Interfaces, "Node") {
			names[nodeMark] = true
		}
		for _, f := range d.Fields {
			names[f.Name] = true
		}
		for _, v := range d.EnumValues {
			names[v.Name] = true
		}
	}
	return loaded{schema: out, refs: references(doc, out)}, nil
}

// checker collects the problems of one figure.
type checker struct {
	schema   schema
	ids      map[string]bool
	problems []string
}

func (c *checker) add(format string, args ...string) {
	list := make([]interface{}, len(args))
	for i, a := range args {
		list[i] = a
	}
	c.problems = append(c.problems, fmt.Sprintf(format, list...))
}

// check returns the problems of the figure, none when it can be drawn.
func (f *figure) check(s schema) []string {
	c := &checker{schema: s, ids: make(map[string]bool)}
	c.text("title", f.Title)
	if (len(f.Panels) == 0) == (len(f.Steps) == 0) {
		c.add("a figure has either panels or steps")
	}
	c.panels(f.Panels)
	c.around(f)
	lanes := make(map[string]bool)
	for _, l := range f.Lanes {
		c.id(l.ID)
		c.text(l.ID, l.Label)
		lanes[l.ID] = true
	}
	for _, st := range f.Steps {
		c.id(st.ID)
		if !lanes[st.Lane] {
			c.add("%s: no lane %q", st.ID, st.Lane)
		}
		c.step(f.Enum, st)
	}
	return c.problems
}

func (c *checker) id(id string) {
	if id == "" || c.ids[id] {
		c.add("the id %q is empty or used twice", id)
	}
	c.ids[id] = true
}

func (c *checker) text(id string, t text) {
	if (t.EN == "") != (t.KO == "") {
		c.add("%s: a text has only one language", id)
	}
}

func (c *checker) state(id, state string) {
	switch state {
	case stateExists, statePartial, statePlanned:
	default:
		c.add("%s: unknown state %q", id, state)
	}
}

// panels checks the places of the panels, the boxes, and that a box refers only to the boxes of
// its panel and of the panels it uses.
func (c *checker) panels(panels []panel) {
	owner := make(map[string]string)
	taken := make(map[[2]int]bool)
	for _, p := range panels {
		c.id(p.ID)
		c.text(p.ID, p.Label)
		c.text(p.ID, p.Note)
		if _, ok := groupUses(p.Group); !ok {
			c.add("%s: unknown group %q", p.ID, p.Group)
		}
		if p.Col < 1 || p.Row < 1 || p.endCol() > columns {
			c.add("%s: is outside the columns", p.ID)
		}
		if len(p.Boxes) == 0 {
			c.add("%s: has no box", p.ID)
		}
		for col := p.Col; col <= p.endCol(); col++ {
			for row := p.Row; row <= p.endRow(); row++ {
				if taken[[2]int{col, row}] {
					c.add("%s: overlaps another panel", p.ID)
				}
				taken[[2]int{col, row}] = true
			}
		}
		for i, b := range p.Boxes {
			c.id(b.ID)
			if b.Owner != "" && (b.Kind == "" || !slices.ContainsFunc(p.Boxes[:i], func(o box) bool { return o.ID == b.Owner })) {
				c.add("%s: the owner %q is not above it, or it is an entity", b.ID, b.Owner)
			}
			c.kind(p, b)
			if b.In != "" {
				c.contained(p, i)
			}
			if i > 0 && p.Boxes[i-1].External && !b.External {
				c.add("%s: comes after an external box", b.ID)
			}
			owner[b.ID] = p.ID
		}
	}
	for _, p := range panels {
		for _, u := range p.Uses {
			i := slices.IndexFunc(panels, func(o panel) bool { return o.ID == u })
			if i < 0 {
				c.add("%s: uses %q, which is no panel", p.ID, u)
				continue
			}
			if o := panels[i]; o.Row <= p.endRow() && (!p.beside(o) || slices.Contains(o.Uses, p.ID)) {
				c.add("%s: the line to %s does not go down or beside: move the panel, or split the figure", p.ID, u)
			}
			if !mayUse(p.Group, panels[i].Group) {
				c.add("%s: the group %s may not depend on %s", p.ID, p.Group, panels[i].Group)
			}
		}
		for i, b := range p.Boxes {
			c.box(b)
			for _, r := range b.Refs {
				from, to := p.ID, owner[r.To]
				if r.Member {
					from, to = to, from
				}
				if from != "" && to != "" && from != to && !uses(panels, from, to) {
					c.add("%s: refers to %s, but the panel %s does not use %s", b.ID, r.To, from, to)
				}
				if j := slices.IndexFunc(p.Boxes, func(o box) bool { return o.ID == r.To }); j >= 0 && j != i && r.To != b.In && (j < i) != r.Member {
					c.add("%s: the line to %s goes up: move the box, or set member", b.ID, r.To)
				}
			}
		}
	}
}

// kind checks that a field names what it belongs to, and that only the records are dangling.
func (c *checker) kind(p panel, b box) {
	switch b.Kind {
	case "", kindRelation:
		if len(b.Of) > 0 {
			c.add("%s: has of, but it is no field", b.ID)
		}
	case kindField, kindDangling:
		if (b.Owner == "") == (len(b.Of) == 0) {
			c.add("%s: a field has either an owner or of", b.ID)
		}
		if b.Kind == kindDangling && p.Group != groupRecord {
			c.add("%s: a dangling field is in the group %s", b.ID, groupRecord)
		}
	default:
		c.add("%s: unknown kind %q", b.ID, b.Kind)
	}
}

// around checks the start and the frames of a figure with panels.
func (c *checker) around(f *figure) {
	find := func(id string) *panel {
		i := slices.IndexFunc(f.Panels, func(p panel) bool { return p.ID == id })
		if i < 0 {
			c.add("%q is no panel", id)
			return nil
		}
		return &f.Panels[i]
	}
	c.text("start", f.Start.Label)
	for _, l := range f.Start.To {
		c.text("start", l.Label)
		if p := find(l.Panel); p != nil && p.Row != 1 {
			c.add("%s: the start goes to the first row only", l.Panel)
		}
	}
	for _, ids := range f.Frames {
		if len(ids) == 0 {
			c.add("a frame has no panel")
		}
		for i, id := range ids {
			p := find(id)
			if p == nil || i == 0 {
				continue
			}
			if o := find(ids[i-1]); o != nil && (o.Row != p.Row || o.endRow() != p.endRow() || o.endCol()+1 != p.Col) {
				c.add("%s: is not right of %s in the same row, so no frame can join them", id, ids[i-1])
			}
		}
	}
}

// contained checks that the box follows the one that contains it or another one in it.
func (c *checker) contained(p panel, i int) {
	b := p.Boxes[i]
	if p.across() > 1 {
		c.add("%s: is in %s, but the panel has several boxes across", b.ID, b.In)
	}
	if i == 0 || (p.Boxes[i-1].ID != b.In && p.Boxes[i-1].In != b.In) {
		c.add("%s: does not follow %q, which contains it", b.ID, b.In)
	}
}

func uses(panels []panel, from, to string) bool {
	return slices.ContainsFunc(panels, func(p panel) bool {
		return p.ID == from && slices.Contains(p.Uses, to)
	})
}

func (c *checker) box(b box) {
	c.text(b.ID, b.Label)
	c.text(b.ID, b.Note)
	c.text(b.ID, b.Makes)
	c.state(b.ID, b.State)
	fields, found := c.schema[b.Type]
	switch {
	case b.Type == "":
	case b.State == statePlanned && found:
		c.add("%s: planned, but the schema has the type %s: update its state", b.ID, b.Type)
	case b.State != statePlanned && !found:
		c.add("%s: the schema has no type %s", b.ID, b.Type)
	}
	if fields["fieldId"] && b.Kind != kindField && b.Kind != kindDangling {
		c.add("%s: the type %s is a field: set its kind", b.ID, b.Type)
	}
	for _, id := range b.Owns {
		if !c.ids[id] {
			c.add("%s: owns %q, which is no box", b.ID, id)
		}
	}
	for _, t := range slices.Concat(b.With, b.Of) {
		if t == every {
			continue
		}
		if _, ok := c.schema[t]; !ok {
			c.add("%s: the schema has no type %s", b.ID, t)
		}
	}
	for _, r := range b.Refs {
		c.text(b.ID, r.Label)
		if r.To == b.ID || !c.ids[r.To] {
			c.add("%s: refers to %q, which is no box", b.ID, r.To)
		}
		if found && !fields[r.Field] {
			c.add("%s: the type %s has no field %q", b.ID, b.Type, r.Field)
		}
	}
	if len(b.Refs) > 0 && b.Type == "" && b.State != statePlanned {
		c.add("%s: has refs and no type", b.ID)
	}
}

func (c *checker) step(enum string, st step) {
	c.text(st.ID, st.Label)
	c.text(st.ID, st.Note)
	c.state(st.ID, st.State)
	if st.Operation != "" && !c.schema["Mutation"][st.Operation] {
		c.add("%s: the schema has no mutation %s", st.ID, st.Operation)
	}
	if st.Result != "" && !c.schema[enum][st.Result] {
		c.add("%s: the enum %s has no value %s", st.ID, enum, st.Result)
	}
}
