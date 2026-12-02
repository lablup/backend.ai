package main

import (
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
)

// tables maps a table name in schema public to its column set.
type tables map[string]map[string]bool

// parseDir applies the Up section of every `*.sql` file of fsys, in name order.
func parseDir(fsys fs.FS) (tables, error) {
	names, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	if len(names) == 0 {
		return nil, fmt.Errorf("no migration file")
	}
	t := tables{}
	for _, name := range names {
		src, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		for _, stmt := range statements(string(src)) {
			if err := t.apply(stmt); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	return t, nil
}

// statements returns the statements of the Up section. Comment lines and the
// StatementBegin/StatementEnd blocks (function bodies) are dropped.
func statements(src string) []string {
	var out []string
	var cur strings.Builder
	opaque := false
	for line := range strings.SplitSeq(src, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "-- +goose Down"):
			return out
		case strings.HasPrefix(trimmed, "-- +goose StatementBegin"):
			opaque = true
			cur.Reset()
			continue
		case strings.HasPrefix(trimmed, "-- +goose StatementEnd"):
			opaque = false
			continue
		case opaque, strings.HasPrefix(trimmed, "--"), trimmed == "":
			continue
		}
		cur.WriteString(line)
		cur.WriteByte('\n')
		if strings.HasSuffix(trimmed, ";") {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	return out
}

func (t tables) apply(stmt string) error {
	stmt = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(stmt), ";"))
	head := strings.Fields(strings.ToUpper(stmt))
	if len(head) < 2 {
		return nil
	}
	switch {
	case head[0] == "CREATE" && head[1] == "TABLE", head[0] == "CREATE" && len(head) > 2 && head[2] == "TABLE" && head[1] == "UNLOGGED":
		return t.create(stmt)
	case head[0] == "DROP" && head[1] == "TABLE":
		return t.drop(stmt)
	case head[0] == "ALTER" && head[1] == "TABLE":
		return t.alter(stmt)
	}
	return nil
}

func (t tables) create(stmt string) error {
	m := regexp.MustCompile(`(?is)^CREATE\s+(?:UNLOGGED\s+)?TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?([\w."]+)\s*\(`).FindStringSubmatchIndex(stmt)
	if m == nil {
		return nil // CREATE TABLE ... AS or PARTITION OF: no column list
	}
	name, ok := tableName(stmt[m[2]:m[3]])
	if !ok {
		return nil
	}
	body, ok := balanced(stmt[m[1]:])
	if !ok {
		return fmt.Errorf("table %s: unbalanced parentheses", name)
	}
	cols := map[string]bool{}
	for _, elem := range splitTop(body) {
		fields := strings.Fields(elem)
		if len(fields) == 0 || isConstraint(fields[0]) {
			continue
		}
		cols[unquote(fields[0])] = true
	}
	if len(cols) == 0 {
		return fmt.Errorf("table %s has no column", name)
	}
	t[name] = cols
	return nil
}

// balanced returns the text up to the parenthesis that closes the one opened before s.
func balanced(s string) (string, bool) {
	depth := 1
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth == 0 {
				return s[:i], true
			}
		}
	}
	return "", false
}

func (t tables) drop(stmt string) error {
	m := regexp.MustCompile(`(?is)^DROP\s+TABLE\s+(?:IF\s+EXISTS\s+)?(.*?)(?:\s+(?:CASCADE|RESTRICT))?$`).FindStringSubmatch(stmt)
	if m == nil {
		return fmt.Errorf("cannot read %q", firstLine(stmt))
	}
	for _, raw := range strings.Split(m[1], ",") {
		if name, ok := tableName(strings.TrimSpace(raw)); ok {
			delete(t, name)
		}
	}
	return nil
}

func (t tables) alter(stmt string) error {
	m := regexp.MustCompile(`(?is)^ALTER\s+TABLE\s+(?:IF\s+EXISTS\s+)?(?:ONLY\s+)?([\w."]+)\s+(.*)$`).FindStringSubmatch(stmt)
	if m == nil {
		return fmt.Errorf("cannot read %q", firstLine(stmt))
	}
	name, ok := tableName(m[1])
	if !ok {
		return nil
	}
	cols, exists := t[name]
	if !exists {
		return fmt.Errorf("ALTER TABLE of unknown table %s", name)
	}
	addRe := regexp.MustCompile(`(?is)^ADD\s+(?:COLUMN\s+)?(?:IF\s+NOT\s+EXISTS\s+)?("[^"]+"|\w+)`)
	dropRe := regexp.MustCompile(`(?is)^DROP\s+COLUMN\s+(?:IF\s+EXISTS\s+)?("[^"]+"|\w+)`)
	renameColRe := regexp.MustCompile(`(?is)^RENAME\s+(?:COLUMN\s+)?("[^"]+"|\w+)\s+TO\s+("[^"]+"|\w+)$`)
	renameRe := regexp.MustCompile(`(?is)^RENAME\s+TO\s+([\w."]+)$`)
	for _, action := range splitTop(m[2]) {
		action = strings.TrimSpace(action)
		switch {
		case renameRe.MatchString(action):
			to, ok := tableName(renameRe.FindStringSubmatch(action)[1])
			if !ok {
				return fmt.Errorf("table %s is renamed out of schema public", name)
			}
			delete(t, name)
			t[to] = cols
			name = to
		case renameColRe.MatchString(action):
			r := renameColRe.FindStringSubmatch(action)
			delete(cols, unquote(r[1]))
			cols[unquote(r[2])] = true
		case dropRe.MatchString(action):
			delete(cols, unquote(dropRe.FindStringSubmatch(action)[1]))
		case addRe.MatchString(action):
			word := addRe.FindStringSubmatch(action)[1]
			if !isConstraint(word) {
				cols[unquote(word)] = true
			}
		}
	}
	return nil
}

// tableName returns the table name when it is in schema public (or unqualified).
func tableName(raw string) (string, bool) {
	raw = strings.TrimPrefix(raw, "public.")
	if strings.Contains(raw, ".") {
		return "", false
	}
	return unquote(raw), true
}

func unquote(s string) string { return strings.Trim(s, `"`) }

func isConstraint(word string) bool {
	switch strings.ToUpper(word) {
	case "CONSTRAINT", "PRIMARY", "UNIQUE", "CHECK", "FOREIGN", "EXCLUDE", "LIKE":
		return true
	}
	return false
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// splitTop splits s at the commas outside parentheses and quotes.
func splitTop(s string) []string {
	var out []string
	depth, start := 0, 0
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == ',' && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}
