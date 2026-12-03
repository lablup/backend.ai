// Package kdoc parses the frontmatter of knowledge documents and validates it against the
// schema of doclint.yaml.
//
// The frontmatter is YAML read with yaml/v3. It holds scalars, lists of scalars or flat
// mappings, and flat mappings; a deeper nesting is a parse error.
package kdoc

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/tools/internal/spec"
)

// Signature is an actor and the date they acted.
type Signature struct {
	By string
	At string
}

// Document is a frontmatter validated against the schema. A value is a string (kinds string
// and enum), a []string, a Signature or a []Signature, under the name of its field.
type Document map[string]any

// Text returns the value of a string or enum field.
func (d Document) Text(name string) string {
	text, _ := d[name].(string)
	return text
}

// Texts returns the values of a string, enum or strings field.
func (d Document) Texts(name string) []string {
	if list, ok := d[name].([]string); ok {
		return list
	}
	if text := d.Text(name); text != "" {
		return []string{text}
	}
	return nil
}

// ParseError is a frontmatter that cannot be parsed.
type ParseError struct {
	Line    int
	Message string
}

func (e *ParseError) Error() string {
	if e.Line == 0 {
		return "frontmatter " + e.Message
	}
	return fmt.Sprintf("frontmatter line %d: %s", e.Line, e.Message)
}

// Raw is the parsed frontmatter. A value is nil, a string, a []any of strings or
// map[string]string, or a map[string]string.
type Raw map[string]any

// IterFiles returns every knowledge document under root, outside the skipped directories.
func IterFiles(root string, schema *spec.Knowledge) ([]string, error) {
	var found []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if path != root && skipped(name, schema) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Name() == schema.FileName {
			found = append(found, path)
		}
		return nil
	})
	return found, err
}

func skipped(name string, schema *spec.Knowledge) bool {
	return slices.Contains(schema.SkippedDirectoryNames, name) ||
		slices.ContainsFunc(schema.SkippedDirectoryPrefixes, func(prefix string) bool {
			return strings.HasPrefix(name, prefix)
		})
}

// Parsed is a knowledge document split into its raw frontmatter and its body lines.
type Parsed struct {
	Raw  Raw
	Body []string
}

// Load returns the raw frontmatter and the body lines of a knowledge document.
func Load(path string) (Parsed, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Parsed{}, err
	}
	return Parse(data)
}

// Parse returns the raw frontmatter and the body lines of the content of a knowledge document.
func Parse(data []byte) (Parsed, error) {
	parts, ok := splitDocument(string(data))
	if !ok {
		return Parsed{}, &ParseError{Line: 1, Message: "missing or unclosed '---' frontmatter fence"}
	}
	raw, err := parseFrontmatter(parts.front)
	if err != nil {
		return Parsed{}, err
	}
	return Parsed{Raw: raw, Body: parts.body}, nil
}

// splitDocument splits a document at its `---` fences. ok is false when a fence is
// missing or unclosed.
func splitDocument(text string) (Frontmatter, bool) {
	lines := SplitLines(text)
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return Frontmatter{}, false
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return Frontmatter{front: lines[1:i], body: lines[i+1:]}, true
		}
	}
	return Frontmatter{}, false
}

// Frontmatter holds the lines of the two parts of a document, without the fences.
type Frontmatter struct {
	front, body []string
}

// SplitLines splits text into lines without the line terminators.
func SplitLines(text string) []string {
	if text == "" {
		return nil
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.TrimSuffix(text, "\n")
	return strings.Split(text, "\n")
}

// parseFrontmatter reads the lines between the fences with yaml/v3. The values are the
// text of the scalars (a date stays a string), a []any of them and flat mappings, or a
// flat map[string]string. A null value is nil.
func parseFrontmatter(lines []string) (Raw, error) {
	// A leading newline makes the line numbers of the errors those of the document.
	var root yaml.Node
	if err := yaml.Unmarshal([]byte("\n"+strings.Join(lines, "\n")), &root); err != nil {
		return nil, &ParseError{Message: err.Error()}
	}
	raw := Raw{}
	if root.Kind == 0 {
		return raw, nil
	}
	err := eachPair(root.Content[0], func(key string, value *yaml.Node) error {
		var err error
		raw[key], err = rawValue(value)
		return err
	})
	return raw, err
}

// eachPair calls fn for every entry of a mapping node. A node of another kind and a
// repeated key are errors.
func eachPair(node *yaml.Node, fn func(key string, value *yaml.Node) error) error {
	if node.Kind != yaml.MappingNode {
		return &ParseError{node.Line, "expected 'key: value' lines"}
	}
	seen := map[string]bool{}
	for i := 0; i < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if seen[key.Value] {
			return &ParseError{key.Line, fmt.Sprintf("duplicate key %q", key.Value)}
		}
		seen[key.Value] = true
		if err := fn(key.Value, value); err != nil {
			return err
		}
	}
	return nil
}

func rawValue(node *yaml.Node) (any, error) {
	switch node.Kind {
	case yaml.ScalarNode:
		if node.Tag == "!!null" {
			return nil, nil
		}
		return node.Value, nil
	case yaml.MappingNode:
		return flatMapping(node)
	case yaml.SequenceNode:
		items := []any{}
		for _, child := range node.Content {
			if child.Kind == yaml.SequenceNode {
				return nil, &ParseError{child.Line, "a list holds scalars and flat mappings only"}
			}
			item, err := rawValue(child)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		return items, nil
	}
	return nil, &ParseError{node.Line, "unsupported value"}
}

// flatMapping reads a mapping whose values are scalars.
func flatMapping(node *yaml.Node) (map[string]string, error) {
	mapping := map[string]string{}
	err := eachPair(node, func(key string, value *yaml.Node) error {
		if value.Kind != yaml.ScalarNode {
			return &ParseError{value.Line, fmt.Sprintf("the value of %q must be a scalar (one nesting level only)", key)}
		}
		mapping[key] = value.Value
		return nil
	})
	return mapping, err
}

// Build validates raw frontmatter against the schema. It returns the document (nil when a
// required field is unusable) and every violation found.
func Build(schema *spec.Knowledge, raw Raw) (Document, []string) {
	b := &builder{schema: schema, raw: raw, document: Document{}}
	usable := true
	for _, field := range schema.Fields {
		b.field(field)
		if _, ok := b.document[field.Name]; field.Required && !ok {
			usable = false
		}
	}
	for _, field := range schema.Fields {
		b.order(field)
	}
	b.signOff()
	if !usable {
		return nil, b.problems
	}
	return b.document, b.problems
}

type builder struct {
	schema   *spec.Knowledge
	raw      Raw
	document Document
	problems []string
}

func (b *builder) problem(format string, args ...any) {
	b.problems = append(b.problems, fmt.Sprintf(format, args...))
}

// field validates one field and keeps its usable value in the document.
func (b *builder) field(field spec.Field) {
	value, present := b.raw[field.Name]
	switch field.Kind {
	case spec.KindString:
		text, ok := value.(string)
		if !ok || strings.TrimSpace(text) == "" {
			if field.Required {
				b.problem("missing or empty required field '%s'", field.Name)
			} else if present {
				b.problem("'%s' must be a non-empty string", field.Name)
			}
			return
		}
		text = strings.TrimSpace(text)
		b.document[field.Name] = text
		if field.Pattern != nil && !field.Pattern.MatchString(text) {
			b.problem("%s %q is not %s", field.Name, text, field.PatternName)
		}
	case spec.KindEnum:
		if !present {
			b.document[field.Name] = field.Default
			return
		}
		text, _ := value.(string)
		if !slices.Contains(field.Values, text) {
			values := slices.Sorted(slices.Values(field.Values))
			b.problem("%s %q is not one of %q", field.Name, fmt.Sprint(value), values)
			text = field.Default
		}
		b.document[field.Name] = text
	case spec.KindStrings:
		if !present {
			if field.Required {
				b.problem("missing or empty required field '%s'", field.Name)
			}
			return
		}
		if list, ok := stringList(value); ok {
			b.document[field.Name] = list
			return
		}
		b.problem("'%s' must be a list of strings", field.Name)
	case spec.KindSignature:
		if !present && !field.Required {
			return
		}
		if sig := b.signature(value, field.Name); sig != nil {
			b.document[field.Name] = *sig
		}
	case spec.KindSignatures:
		if !present {
			if field.Required {
				b.signature(value, field.Name)
			}
			return
		}
		if list := b.signatures(value, field.Name); list != nil {
			b.document[field.Name] = list
		}
	}
}

// order checks that the date of a field is not older than the field it must not precede.
func (b *builder) order(field spec.Field) {
	later, ok := b.document[field.Name].(Signature)
	earlier, found := b.document[field.NotBefore].(Signature)
	if ok && found && later.At < earlier.At {
		b.problem("%s (%s) is older than %s (%s)", field.Name, later.At, field.NotBefore, earlier.At)
	}
}

func (b *builder) signOff() {
	name := b.schema.SignOff.Field
	entries, _ := b.document[name].([]Signature)
	if len(entries) == 0 {
		return
	}
	latest := slices.MaxFunc(entries, func(x, y Signature) int { return strings.Compare(x.At, y.At) }).At
	for _, changedName := range b.schema.SignOff.Changed {
		changed, ok := b.document[changedName].(Signature)
		if !ok {
			continue
		}
		if latest < changed.At {
			b.problem("%s (%s) is older than the last change (%s) — a meaningful change must clear '%s'",
				name, latest, changed.At, name)
		}
		return
	}
}

func stringList(value any) ([]string, bool) {
	list, ok := value.([]any)
	if !ok {
		return nil, false
	}
	result := make([]string, 0, len(list))
	for _, item := range list {
		text, ok := item.(string)
		if !ok {
			return nil, false
		}
		result = append(result, text)
	}
	return result, true
}

func (b *builder) signature(value any, key string) *Signature {
	keys := b.schema.Signature
	mapping, ok := value.(map[string]string)
	if !ok || mapping[keys.Actor] == "" || mapping[keys.Date] == "" {
		b.problem("missing '%s' with '%s' and '%s'", key, keys.Actor, keys.Date)
		return nil
	}
	if !keys.DatePattern.MatchString(mapping[keys.Date]) {
		b.problem("%s.%s must be %s, got %q", key, keys.Date, keys.DateFormat, mapping[keys.Date])
		return nil
	}
	return &Signature{By: mapping[keys.Actor], At: mapping[keys.Date]}
}

func (b *builder) signatures(value any, key string) []Signature {
	entries, ok := value.([]any)
	if !ok {
		entries = []any{value}
	}
	var result []Signature
	for _, entry := range entries {
		sig := b.signature(entry, key)
		if sig == nil {
			return nil
		}
		result = append(result, *sig)
	}
	return result
}
