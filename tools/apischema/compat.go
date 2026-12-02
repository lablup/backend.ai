package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"go.yaml.in/yaml/v3"
)

const compatAllowlist = "api/compat/allowlist.yaml"

// allowEntry allows one breaking change. Change is the line `compat` prints
// for it, and WebUI is the issue that adapts the WebUI.
type allowEntry struct {
	Change string `yaml:"change"`
	WebUI  string `yaml:"webui"`
}

type allowFile struct {
	Entries []allowEntry `yaml:"entries"`
}

// readAllowlist reads the allowlist and checks each entry. A missing file is an empty list.
func readAllowlist(path string) ([]allowEntry, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f allowFile
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil && err.Error() != "EOF" {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	seen := map[string]bool{}
	for i, e := range f.Entries {
		e.Change, e.WebUI = strings.TrimSpace(e.Change), strings.TrimSpace(e.WebUI)
		f.Entries[i] = e
		switch {
		case e.Change == "":
			return nil, fmt.Errorf("%s: entry %d has no change", path, i+1)
		case e.WebUI == "":
			return nil, fmt.Errorf("%s: entry %q has no webui issue", path, e.Change)
		case seen[e.Change]:
			return nil, fmt.Errorf("%s: change %q is listed twice", path, e.Change)
		}
		seen[e.Change] = true
	}
	return f.Entries, nil
}

// applyAllowlist returns the failures: each change no entry allows, and each
// entry that matches no change.
func applyAllowlist(changes []string, entries []allowEntry) []string {
	allowed := map[string]bool{}
	for _, e := range entries {
		allowed[e.Change] = true
	}
	present := map[string]bool{}
	var failures []string
	for _, c := range changes {
		present[c] = true
		if !allowed[c] {
			failures = append(failures, "breaking change not in "+compatAllowlist+": "+c)
		}
	}
	for _, e := range entries {
		if !present[e.Change] {
			failures = append(failures, fmt.Sprintf("allowlist entry matches no breaking change (remove it): %s (webui: %s)", e.Change, e.WebUI))
		}
	}
	return failures
}

// compatChanges lists the breaking changes of the merged schemas against the snapshots.
func compatChanges(root string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(root, gqlSnapshot))
	if err != nil {
		return nil, err
	}
	snapshot, err := parseGQL(gqlSnapshot, data)
	if err != nil {
		return nil, err
	}
	merged, problems, err := gqlMerge(filepath.Join(root, gqlNewDir), filepath.Join(root, gqlDir))
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("the merged graphql schema has problems; run apischema check\n%s", strings.Join(problems, "\n"))
	}
	dropEmptyRoots(merged)
	changes := gqlBreaking(snapshot, merged)

	snap, err := readSnapshot(filepath.Join(root, restSnapshot))
	if err != nil {
		return nil, err
	}
	want, err := restExpected(snap)
	if err != nil {
		return nil, err
	}
	got, problems, err := restMerge(filepath.Join(root, restNewDir), filepath.Join(root, restDir))
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("the merged openapi has problems; run apischema check\n%s", strings.Join(problems, "\n"))
	}
	return append(changes, restBreaking(want, normalize(got).(object))...), nil
}

// compat fails on a breaking change the allowlist does not name, and on an
// allowlist entry that names none.
func compat(root string) error {
	changes, err := compatChanges(root)
	if err != nil {
		return err
	}
	entries, err := readAllowlist(filepath.Join(root, compatAllowlist))
	if err != nil {
		return err
	}
	failures := applyAllowlist(changes, entries)
	if len(failures) == 0 {
		fmt.Printf("apischema: %d breaking changes, all in the allowlist\n", len(changes))
		return nil
	}
	return fmt.Errorf("%d problems in the compatibility check\n%s", len(failures), strings.Join(failures, "\n"))
}

func sortedUnique(in []string) []string {
	sort.Strings(in)
	out := in[:0]
	for i, s := range in {
		if i == 0 || s != in[i-1] {
			out = append(out, s)
		}
	}
	return out
}

// gqlFlat is a type with its definitions and extensions folded together.
type gqlFlat struct {
	kind    ast.DefinitionKind
	fields  map[string]*ast.FieldDefinition
	ifaces  map[string]bool
	enums   map[string]bool
	members map[string]bool
}

func flattenGQL(doc *ast.SchemaDocument) map[string]*gqlFlat {
	out := map[string]*gqlFlat{}
	add := func(d *ast.Definition) {
		f := out[d.Name]
		if f == nil {
			f = &gqlFlat{kind: d.Kind, fields: map[string]*ast.FieldDefinition{}, ifaces: map[string]bool{}, enums: map[string]bool{}, members: map[string]bool{}}
			out[d.Name] = f
		}
		for _, fd := range d.Fields {
			f.fields[fd.Name] = fd
		}
		for _, i := range d.Interfaces {
			f.ifaces[i] = true
		}
		for _, v := range d.EnumValues {
			f.enums[v.Name] = true
		}
		for _, m := range d.Types {
			f.members[m] = true
		}
	}
	for _, d := range doc.Definitions {
		add(d)
	}
	for _, d := range doc.Extensions {
		add(d)
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// typeCompat reports whether a value of type old can be served as new (output)
// or accepted as new (input): an output may become non-null, an input may
// become nullable, and nothing else changes.
func typeCompat(old, cur *ast.Type, output bool) bool {
	if (old.Elem == nil) != (cur.Elem == nil) {
		return false
	}
	if old.NonNull != cur.NonNull {
		if output != cur.NonNull {
			return false
		}
	}
	if old.Elem != nil {
		return typeCompat(old.Elem, cur.Elem, output)
	}
	return old.NamedType == cur.NamedType
}

// inputCompat is typeCompat for an input, which may also become non-null when
// it has a default value.
func inputCompat(old, cur *ast.Type, def *ast.Value) bool {
	if typeCompat(old, cur, false) {
		return true
	}
	if def == nil {
		return false
	}
	o, c := *old, *cur
	o.NonNull, c.NonNull = false, false
	return typeCompat(&o, &c, false)
}

func required(t *ast.Type, def *ast.Value) bool {
	return t.NonNull && def == nil
}

// gqlBreaking lists the breaking changes from the snapshot to the merged schema.
func gqlBreaking(snapshot, merged *ast.SchemaDocument) []string {
	oldTypes, newTypes := flattenGQL(snapshot), flattenGQL(merged)
	roots := gqlRoots(snapshot)
	var out []string
	hidden := func(name string) bool { return isFederationName(name) || special(name) }
	for _, name := range sortedKeys(oldTypes) {
		if hidden(name) {
			continue
		}
		o, n := oldTypes[name], newTypes[name]
		if n == nil {
			if !roots[name] {
				out = append(out, "graphql type removed: "+name)
				continue
			}
			n = &gqlFlat{kind: o.kind}
		}
		if o.kind != n.kind {
			out = append(out, fmt.Sprintf("graphql type kind changed: %s (%s -> %s)", name, o.kind, n.kind))
			continue
		}
		switch o.kind {
		case ast.Object, ast.Interface:
			for _, i := range sortedKeys(o.ifaces) {
				if !n.ifaces[i] {
					out = append(out, fmt.Sprintf("graphql interface removed: %s implements %s", name, i))
				}
			}
			out = append(out, gqlFieldChanges(name, o, n, "field")...)
		case ast.InputObject:
			out = append(out, gqlFieldChanges(name, o, n, "input field")...)
			for _, f := range sortedKeys(n.fields) {
				if o.fields[f] == nil && required(n.fields[f].Type, n.fields[f].DefaultValue) {
					out = append(out, fmt.Sprintf("graphql input field required added: %s.%s", name, f))
				}
			}
		case ast.Enum:
			for _, v := range sortedKeys(o.enums) {
				if !n.enums[v] {
					out = append(out, fmt.Sprintf("graphql enum value removed: %s.%s", name, v))
				}
			}
		case ast.Union:
			for _, m := range sortedKeys(o.members) {
				if !n.members[m] {
					out = append(out, fmt.Sprintf("graphql union member removed: %s = %s", name, m))
				}
			}
		}
	}
	return sortedUnique(out)
}

// gqlFieldChanges compares the fields of an object, interface or input type.
func gqlFieldChanges(name string, o, n *gqlFlat, noun string) []string {
	input := noun == "input field"
	var out []string
	for _, f := range sortedKeys(o.fields) {
		if isFederationName(f) {
			continue
		}
		of, nf := o.fields[f], n.fields[f]
		if nf == nil {
			out = append(out, fmt.Sprintf("graphql %s removed: %s.%s", noun, name, f))
			continue
		}
		if (input && !inputCompat(of.Type, nf.Type, nf.DefaultValue)) || (!input && !typeCompat(of.Type, nf.Type, true)) {
			out = append(out, fmt.Sprintf("graphql %s type changed: %s.%s (%s -> %s)", noun, name, f, of.Type, nf.Type))
		}
		oldArgs := map[string]*ast.ArgumentDefinition{}
		for _, a := range of.Arguments {
			oldArgs[a.Name] = a
		}
		newArgs := map[string]*ast.ArgumentDefinition{}
		for _, a := range nf.Arguments {
			newArgs[a.Name] = a
		}
		for _, a := range sortedKeys(oldArgs) {
			na := newArgs[a]
			if na == nil {
				out = append(out, fmt.Sprintf("graphql argument removed: %s.%s(%s)", name, f, a))
				continue
			}
			if !inputCompat(oldArgs[a].Type, na.Type, na.DefaultValue) {
				out = append(out, fmt.Sprintf("graphql argument type changed: %s.%s(%s) (%s -> %s)", name, f, a, oldArgs[a].Type, na.Type))
			}
		}
		for _, a := range sortedKeys(newArgs) {
			if oldArgs[a] == nil && required(newArgs[a].Type, newArgs[a].DefaultValue) {
				out = append(out, fmt.Sprintf("graphql argument required added: %s.%s(%s)", name, f, a))
			}
		}
	}
	return out
}

// restBreaking lists the breaking changes from the snapshot's /v2 part to the merged document.
func restBreaking(oldDoc, newDoc object) []string {
	c := &restCompare{
		oldSchemas: schemasOf(oldDoc),
		newSchemas: schemasOf(newDoc),
		seen:       map[string]bool{},
	}
	oldPaths, _ := oldDoc["paths"].(object)
	newPaths, _ := newDoc["paths"].(object)
	for _, p := range sortedKeys(oldPaths) {
		oi, _ := oldPaths[p].(object)
		ni, ok := newPaths[p].(object)
		if !ok {
			c.add("path removed: " + p)
			continue
		}
		for _, m := range httpMethods {
			oo, ok := oi[m].(object)
			if !ok {
				continue
			}
			label := strings.ToUpper(m) + " " + p
			no, ok := ni[m].(object)
			if !ok {
				c.add("operation removed: " + label)
				continue
			}
			c.operation(label, oi, ni, oo, no)
		}
	}
	return sortedUnique(c.out)
}

func schemasOf(doc object) object {
	comps, _ := doc["components"].(object)
	s, _ := comps["schemas"].(object)
	return s
}

type restCompare struct {
	oldSchemas, newSchemas object
	seen                   map[string]bool
	out                    []string
}

func (c *restCompare) add(s string) { c.out = append(c.out, "openapi "+s) }

// parameters merges the path item's and the operation's parameters by location and name.
func parameters(item, op object) map[string]object {
	out := map[string]object{}
	for _, src := range []object{item, op} {
		list, _ := src["parameters"].([]any)
		for _, p := range list {
			po, ok := p.(object)
			if !ok {
				continue
			}
			in, _ := po["in"].(string)
			name, _ := po["name"].(string)
			out[in+" "+name] = po
		}
	}
	return out
}

func (c *restCompare) operation(label string, oldItem, newItem, oldOp, newOp object) {
	oldParams, newParams := parameters(oldItem, oldOp), parameters(newItem, newOp)
	for _, k := range sortedKeys(oldParams) {
		np, ok := newParams[k]
		if !ok {
			c.add(fmt.Sprintf("parameter removed: %s (%s)", label, k))
			continue
		}
		if r, _ := np["required"].(bool); r {
			if or, _ := oldParams[k]["required"].(bool); !or {
				c.add(fmt.Sprintf("parameter required added: %s (%s)", label, k))
			}
		}
		c.schema(oldParams[k]["schema"], np["schema"], false, fmt.Sprintf("%s parameter %s", label, k), "")
	}
	for _, k := range sortedKeys(newParams) {
		if _, ok := oldParams[k]; ok {
			continue
		}
		if r, _ := newParams[k]["required"].(bool); r {
			c.add(fmt.Sprintf("parameter required added: %s (%s)", label, k))
		}
	}

	oldBody, hadBody := oldOp["requestBody"].(object)
	newBody, hasBody := newOp["requestBody"].(object)
	switch {
	case hadBody && !hasBody:
		c.add("request body removed: " + label)
	case !hadBody && hasBody:
		if r, _ := newBody["required"].(bool); r {
			c.add("request body required added: " + label)
		}
	case hadBody && hasBody:
		if r, _ := newBody["required"].(bool); r {
			if or, _ := oldBody["required"].(bool); !or {
				c.add("request body required added: " + label)
			}
		}
		c.content(label+" request", oldBody, newBody, false)
	}

	oldResp, _ := oldOp["responses"].(object)
	newResp, _ := newOp["responses"].(object)
	for _, code := range sortedKeys(oldResp) {
		or, _ := oldResp[code].(object)
		nr, ok := newResp[code].(object)
		if !ok {
			c.add(fmt.Sprintf("response removed: %s %s", label, code))
			continue
		}
		c.content(fmt.Sprintf("%s response %s", label, code), or, nr, true)
	}
}

// content compares the media types of a request body or a response.
func (c *restCompare) content(where string, o, n object, output bool) {
	oc, _ := o["content"].(object)
	nc, _ := n["content"].(object)
	for _, mt := range sortedKeys(oc) {
		om, _ := oc[mt].(object)
		nm, ok := nc[mt].(object)
		if !ok {
			c.add(fmt.Sprintf("content type removed: %s (%s)", where, mt))
			continue
		}
		c.schema(om["schema"], nm["schema"], output, where+" "+mt, "")
	}
}

func refName(v any) string {
	if m, ok := v.(object); ok {
		if r, ok := m["$ref"].(string); ok {
			return strings.TrimPrefix(r, schemaRefPfx)
		}
	}
	return ""
}

func typeSet(v any) map[string]bool {
	out := map[string]bool{}
	switch t := v.(type) {
	case string:
		out[t] = true
	case []any:
		for _, e := range t {
			if s, ok := e.(string); ok {
				out[s] = true
			}
		}
	}
	return out
}

func subset(a, b map[string]bool) bool {
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

func joinSet(s map[string]bool) string {
	return strings.Join(sortedKeys(s), "|")
}

// schema compares two schemas. A change under a named schema is reported
// against that schema, so the operations that share it report it once.
func (c *restCompare) schema(o, n any, output bool, where, spath string) {
	on, nn := refName(o), refName(n)
	if on != "" || nn != "" {
		dir := "request"
		if output {
			dir = "response"
		}
		key := dir + " " + on + " " + nn
		if c.seen[key] {
			return
		}
		c.seen[key] = true
		if on != "" {
			o = c.oldSchemas[on]
		}
		if nn != "" {
			n = c.newSchemas[nn]
		}
		label := on
		if label == "" {
			label = nn
		}
		where, spath = "schema "+label+" ("+dir+")", ""
	}
	om, ok1 := o.(object)
	nm, ok2 := n.(object)
	if !ok1 || !ok2 {
		return
	}
	at := func(kind string) string {
		return fmt.Sprintf("%s: %s%s", kind, where, spath)
	}
	ot, nt := typeSet(om["type"]), typeSet(nm["type"])
	if len(ot) > 0 && len(nt) > 0 {
		ok := subset(nt, ot)
		if !output {
			ok = subset(ot, nt)
		}
		if !ok {
			c.add(fmt.Sprintf("%s (%s -> %s)", at("type changed"), joinSet(ot), joinSet(nt)))
			return
		}
	}
	if oe, ok := om["enum"].([]any); ok {
		if ne, ok := nm["enum"].([]any); ok {
			for _, v := range oe {
				if !containsValue(ne, v) {
					c.add(fmt.Sprintf("%s (%v)", at("enum value removed"), v))
				}
			}
		}
	}
	op, _ := om["properties"].(object)
	np, _ := nm["properties"].(object)
	oreq, nreq := typeSet(om["required"]), typeSet(nm["required"])
	for _, p := range sortedKeys(op) {
		sub := spath + "." + p
		if _, ok := np[p]; !ok {
			c.add(at("property removed") + "." + p)
			continue
		}
		c.schema(op[p], np[p], output, where, sub)
		if output && oreq[p] && !nreq[p] {
			c.add(at("property required removed") + "." + p)
		}
	}
	if !output {
		for _, p := range sortedKeys(nreq) {
			if !oreq[p] {
				c.add(at("property required added") + "." + p)
			}
		}
	}
	if oi, ok := om["items"]; ok {
		if ni, ok := nm["items"]; ok {
			c.schema(oi, ni, output, where, spath+"[]")
		}
	}
	if oa, ok := om["additionalProperties"].(object); ok {
		if na, ok := nm["additionalProperties"].(object); ok {
			c.schema(oa, na, output, where, spath+".*")
		}
	}
	for _, kw := range []string{"allOf", "oneOf", "anyOf"} {
		ol, _ := om[kw].([]any)
		nl, _ := nm[kw].([]any)
		if len(ol) == 0 && len(nl) == 0 {
			continue
		}
		if len(ol) != len(nl) {
			c.add(fmt.Sprintf("%s (%s)", at("composition changed"), kw))
			continue
		}
		for i := range ol {
			c.schema(ol[i], nl[i], output, where, fmt.Sprintf("%s<%s[%d]>", spath, kw, i))
		}
	}
}

func containsValue(list []any, v any) bool {
	for _, e := range list {
		if reflect.DeepEqual(e, v) {
			return true
		}
	}
	return false
}
