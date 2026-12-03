package main

import (
	"io/fs"
	"regexp"
	"slices"
	"strings"
)

// foreignKey is a column that refers to a column of another table.
type foreignKey struct {
	Table, Column       string
	RefTable, RefColumn string
}

// constraints is what the migrations say about the foreign keys and the nullability of a
// column. It follows CREATE TABLE and ALTER TABLE (ADD COLUMN, ADD CONSTRAINT, ALTER COLUMN
// SET and DROP NOT NULL) and ignores a rename and a drop of a column or a table, so it is
// read next to `tables`, not instead of it.
type constraints struct {
	foreignKeys []foreignKey
	notNull     map[string]map[string]bool // table -> column -> NOT NULL
	re          regexps
}

// parseConstraints applies the Up section of every `*.sql` file of fsys, in name order.
func parseConstraints(fsys fs.FS) (*constraints, error) {
	names, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	c := &constraints{notNull: map[string]map[string]bool{}, re: newRegexps()}
	for _, name := range names {
		src, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		for _, stmt := range statements(string(src)) {
			c.apply(stmt)
		}
	}
	return c, nil
}

type regexps struct {
	create, alter, fk, inlineRef, pk, setNotNull, dropNotNull, addColumn *regexp.Regexp
}

func newRegexps() regexps {
	return regexps{
		create:      regexp.MustCompile(`(?is)^CREATE\s+(?:UNLOGGED\s+)?TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?([\w."]+)\s*\(`),
		alter:       regexp.MustCompile(`(?is)^ALTER\s+TABLE\s+(?:IF\s+EXISTS\s+)?(?:ONLY\s+)?([\w."]+)\s+(.*)$`),
		fk:          regexp.MustCompile(`(?is)FOREIGN\s+KEY\s*\(([^)]*)\)\s*REFERENCES\s+([\w."]+)\s*\(([^)]*)\)`),
		inlineRef:   regexp.MustCompile(`(?is)\bREFERENCES\s+([\w."]+)\s*\(([^)]*)\)`),
		pk:          regexp.MustCompile(`(?is)PRIMARY\s+KEY\s*\(([^)]*)\)`),
		setNotNull:  regexp.MustCompile(`(?is)^ALTER\s+(?:COLUMN\s+)?("[^"]+"|\w+)\s+SET\s+NOT\s+NULL`),
		dropNotNull: regexp.MustCompile(`(?is)^ALTER\s+(?:COLUMN\s+)?("[^"]+"|\w+)\s+DROP\s+NOT\s+NULL`),
		addColumn:   regexp.MustCompile(`(?is)^ADD\s+(?:COLUMN\s+)?(?:IF\s+NOT\s+EXISTS\s+)?("[^"]+"|\w+)\s+(.*)$`),
	}
}

func (c *constraints) apply(stmt string) {
	stmt = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(stmt), ";"))
	if m := c.re.create.FindStringSubmatchIndex(stmt); m != nil {
		table, ok := tableName(stmt[m[2]:m[3]])
		body, balancedOK := balanced(stmt[m[1]:])
		if !ok || !balancedOK {
			return
		}
		c.notNull[table] = map[string]bool{}
		for _, elem := range splitTop(body) {
			c.element(table, strings.TrimSpace(elem))
		}
		return
	}
	m := c.re.alter.FindStringSubmatch(stmt)
	if m == nil {
		return
	}
	table, ok := tableName(m[1])
	if !ok || c.notNull[table] == nil {
		return
	}
	for _, action := range splitTop(m[2]) {
		action = strings.TrimSpace(action)
		switch {
		case c.re.setNotNull.MatchString(action):
			c.notNull[table][unquote(c.re.setNotNull.FindStringSubmatch(action)[1])] = true
		case c.re.dropNotNull.MatchString(action):
			c.notNull[table][unquote(c.re.dropNotNull.FindStringSubmatch(action)[1])] = false
		case c.re.addColumn.MatchString(action) && !isConstraint(c.re.addColumn.FindStringSubmatch(action)[1]):
			add := c.re.addColumn.FindStringSubmatch(action)
			c.element(table, add[1]+" "+add[2])
		default:
			c.constraint(table, action)
		}
	}
}

// element reads one element of a column list: a column or a table constraint.
func (c *constraints) element(table, elem string) {
	fields := strings.Fields(elem)
	if len(fields) == 0 {
		return
	}
	if isConstraint(fields[0]) {
		c.constraint(table, elem)
		return
	}
	col := unquote(fields[0])
	upper := strings.ToUpper(elem)
	c.notNull[table][col] = strings.Contains(upper, "NOT NULL") || strings.Contains(upper, "PRIMARY KEY")
	if m := c.re.inlineRef.FindStringSubmatch(elem); m != nil {
		if rt, ok := tableName(m[1]); ok {
			c.foreignKeys = append(c.foreignKeys, foreignKey{table, col, rt, unquote(strings.TrimSpace(m[2]))})
		}
	}
}

// constraint reads a table constraint: FOREIGN KEY and PRIMARY KEY.
func (c *constraints) constraint(table, text string) {
	if m := c.re.fk.FindStringSubmatch(text); m != nil {
		rt, ok := tableName(m[2])
		cols, refs := splitNames(m[1]), splitNames(m[3])
		if ok && len(cols) == len(refs) {
			for i := range cols {
				c.foreignKeys = append(c.foreignKeys, foreignKey{table, cols[i], rt, refs[i]})
			}
		}
	}
	if m := c.re.pk.FindStringSubmatch(text); m != nil {
		for _, col := range splitNames(m[1]) {
			c.notNull[table][col] = true
		}
	}
}

func splitNames(s string) []string {
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		out = append(out, unquote(strings.TrimSpace(part)))
	}
	return out
}
