package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	restSnapshot   = "api/legacy/rest/openapi.json"
	restDir        = "api/legacy/rest/v2"
	restNewDir     = "api/openapi"
	restComponents = "components"
	restRoot       = "root"
	restPrefix     = "/v2"
	schemaRefPfx   = "#/components/schemas/"
)

func httpMethods() []string {
	return []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}
}

func nameOK() *regexp.Regexp {
	return regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
}

type object = map[string]any

func isV2Path(p string) bool {
	return p == restPrefix || strings.HasPrefix(p, restPrefix+"/")
}

// normalize turns decoded JSON numbers into int64 or float64, so the JSON
// and YAML decoders give the same values.
func normalize(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i
		}
		f, _ := t.Float64()
		return f
	case map[string]any:
		for k, e := range t {
			t[k] = normalize(e)
		}
	case []any:
		for i, e := range t {
			t[i] = normalize(e)
		}
	}
	return v
}

func readSnapshot(path string) (object, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var doc object
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return normalize(doc).(object), nil
}

// schemaRefs collects the schema names a value refers to. A reference to
// anything else is an error: the split files hold schemas only.
func schemaRefs(v any, out map[string]bool) error {
	switch t := v.(type) {
	case map[string]any:
		for k, e := range t {
			if ref, ok := e.(string); ok && k == "$ref" {
				name, found := strings.CutPrefix(ref, schemaRefPfx)
				if !found {
					return fmt.Errorf("unsupported $ref %q", ref)
				}
				out[name] = true
				continue
			}
			if err := schemaRefs(e, out); err != nil {
				return err
			}
		}
	case []any:
		for _, e := range t {
			if err := schemaRefs(e, out); err != nil {
				return err
			}
		}
	}
	return nil
}

// schemaClosure returns the schemas reachable from the seeds.
func schemaClosure(schemas object, seeds map[string]bool) (map[string]bool, error) {
	seen := map[string]bool{}
	stack := make([]string, 0, len(seeds))
	for n := range seeds {
		stack = append(stack, n)
	}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[n] {
			continue
		}
		seen[n] = true
		s, ok := schemas[n]
		if !ok {
			return nil, fmt.Errorf("schema %s is referenced but not defined", n)
		}
		next := map[string]bool{}
		if err := schemaRefs(s, next); err != nil {
			return nil, fmt.Errorf("schema %s: %w", n, err)
		}
		for m := range next {
			stack = append(stack, m)
		}
	}
	return seen, nil
}

func isMethod(k string) bool {
	for _, m := range httpMethods() {
		if m == k {
			return true
		}
	}
	return false
}

// tagFile maps a tag to its file name: `v2/deployments/revision-presets` is
// `deployments-revision-presets`.
func tagFile(tag string) string {
	return strings.ReplaceAll(strings.TrimPrefix(tag, "v2/"), "/", "-")
}

// splitPaths groups the operations of the /v2 paths by their first tag.
func splitPaths(paths object) (map[string]object, error) {
	byTag := map[string]object{}
	names := make([]string, 0, len(paths))
	for p := range paths {
		if isV2Path(p) {
			names = append(names, p)
		}
	}
	sort.Strings(names)
	for _, p := range names {
		item, ok := paths[p].(object)
		if !ok {
			return nil, fmt.Errorf("path %s is not an object", p)
		}
		shared := object{}
		ops := map[string]object{}
		for k, v := range item {
			if !isMethod(k) {
				shared[k] = v
				continue
			}
			op, ok := v.(object)
			if !ok {
				return nil, fmt.Errorf("%s %s is not an object", k, p)
			}
			tags, _ := op["tags"].([]any)
			if len(tags) == 0 {
				return nil, fmt.Errorf("%s %s has no tag", strings.ToUpper(k), p)
			}
			tag, _ := tags[0].(string)
			if ops[tag] == nil {
				ops[tag] = object{}
			}
			ops[tag][k] = v
		}
		for tag, o := range ops {
			for k, v := range shared {
				o[k] = v
			}
			if byTag[tag] == nil {
				byTag[tag] = object{}
			}
			byTag[tag][p] = o
		}
	}
	return byTag, nil
}

func writeYAML(path string, v any) error {
	data, err := encodeYAML(v)
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// encodeYAML returns v as YAML. The encoder is closed before the result is read.
func encodeYAML(v any) (data []byte, err error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	defer func() {
		if cerr := enc.Close(); cerr != nil && err == nil {
			err = cerr
		}
		if err == nil {
			data = buf.Bytes()
		}
	}()
	enc.SetIndent(2)
	return nil, enc.Encode(v)
}

func readYAML(path string) (object, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc object
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return doc, nil
}

func restSplit(root string) error {
	doc, err := readSnapshot(filepath.Join(root, restSnapshot))
	if err != nil {
		return err
	}
	paths, _ := doc["paths"].(object)
	comps, _ := doc["components"].(object)
	schemas, _ := comps["schemas"].(object)
	byTag, err := splitPaths(paths)
	if err != nil {
		return err
	}
	tags := make([]string, 0, len(byTag))
	for t := range byTag {
		tags = append(tags, t)
	}
	sort.Strings(tags)

	files := map[string]string{}
	users := map[string]map[string]bool{}
	for _, t := range tags {
		f := tagFile(t)
		if f == restRoot || !nameOK().MatchString(f) {
			return fmt.Errorf("tag %q cannot be a file name", t)
		}
		if prev, dup := files[f]; dup {
			return fmt.Errorf("tags %q and %q share the file %s", prev, t, f)
		}
		files[f] = t
		seeds := map[string]bool{}
		if err := schemaRefs(byTag[t], seeds); err != nil {
			return fmt.Errorf("tag %s: %w", t, err)
		}
		closure, err := schemaClosure(schemas, seeds)
		if err != nil {
			return fmt.Errorf("tag %s: %w", t, err)
		}
		for n := range closure {
			if users[n] == nil {
				users[n] = map[string]bool{}
			}
			users[n][t] = true
		}
	}

	dir := filepath.Join(root, restDir)
	if err := removeGlob(filepath.Join(dir, "*.yaml")); err != nil {
		return err
	}
	if err := removeGlob(filepath.Join(dir, restComponents, "*.yaml")); err != nil {
		return err
	}
	own := map[string]object{}
	shared := 0
	for n, ts := range users {
		if !nameOK().MatchString(n) {
			return fmt.Errorf("schema %q cannot be a file name", n)
		}
		if len(ts) > 1 {
			shared++
			if err := writeYAML(filepath.Join(dir, restComponents, n+".yaml"), object{n: schemas[n]}); err != nil {
				return err
			}
			continue
		}
		for t := range ts {
			if own[t] == nil {
				own[t] = object{}
			}
			own[t][n] = schemas[n]
		}
	}
	for _, t := range tags {
		content := object{"paths": byTag[t]}
		if len(own[t]) > 0 {
			content["components"] = object{"schemas": own[t]}
		}
		if err := writeYAML(filepath.Join(dir, tagFile(t)+".yaml"), content); err != nil {
			return err
		}
	}
	rootDoc := object{"openapi": doc["openapi"], "info": doc["info"]}
	if sec, ok := comps["securitySchemes"]; ok {
		rootDoc["components"] = object{"securitySchemes": sec}
	}
	if err := writeYAML(filepath.Join(dir, restRoot+".yaml"), rootDoc); err != nil {
		return err
	}
	diffs, err := restRoundTrip(root)
	if err != nil {
		return err
	}
	if len(diffs) > 0 {
		return fmt.Errorf("the split files do not merge into the snapshot\n%s", strings.Join(diffs, "\n"))
	}
	fmt.Printf("openapi: %d tag files and %d shared schemas in %s\n", len(tags), shared, restDir)
	return nil
}

// restExpected is the part of the snapshot the split files cover: the /v2
// paths and the schemas they reach.
func restExpected(doc object) (object, error) {
	paths, _ := doc["paths"].(object)
	comps, _ := doc["components"].(object)
	schemas, _ := comps["schemas"].(object)
	v2 := object{}
	for p, item := range paths {
		if isV2Path(p) {
			v2[p] = item
		}
	}
	seeds := map[string]bool{}
	if err := schemaRefs(v2, seeds); err != nil {
		return nil, err
	}
	closure, err := schemaClosure(schemas, seeds)
	if err != nil {
		return nil, err
	}
	reach := object{}
	for n := range closure {
		reach[n] = schemas[n]
	}
	outComps := object{"schemas": reach}
	if sec, ok := comps["securitySchemes"]; ok {
		outComps["securitySchemes"] = sec
	}
	return object{"openapi": doc["openapi"], "info": doc["info"], "paths": v2, "components": outComps}, nil
}

// restMerge reads the files of the directories into one document and reports
// the paths, operations and schemas that two files define differently. The
// `openapi`, `info` and `securitySchemes` come from the first `root.yaml`.
// A directory may be absent.
func restMerge(dirs ...string) (mergeResult[object], error) {
	paths, schemas := object{}, object{}
	var rootDoc object
	var problems []string
	schemaSource := map[string]string{}
	schemaSide := map[string]int{}
	opSource := map[string]string{}
	side := 0
	// A schema defined in files of two directories is allowed when the two
	// definitions are equal.
	addSchema := func(file, name string, v any) {
		if prev, dup := schemaSource[name]; dup {
			switch {
			case schemaSide[name] == side:
				problems = append(problems, fmt.Sprintf("openapi: schema %s is defined in %s and %s", name, prev, file))
			case !reflect.DeepEqual(schemas[name], v):
				problems = append(problems, fmt.Sprintf("openapi: schema %s is defined differently in %s and %s", name, prev, file))
			}
			return
		}
		schemaSource[name] = file
		schemaSide[name] = side
		schemas[name] = v
	}
	label := func(f string) string {
		return filepath.Join(filepath.Base(filepath.Dir(f)), filepath.Base(f))
	}
	var files []string
	sides := map[string]int{}
	for i, dir := range dirs {
		tags, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
		if err != nil {
			return mergeResult[object]{}, err
		}
		comps, err := filepath.Glob(filepath.Join(dir, restComponents, "*.yaml"))
		if err != nil {
			return mergeResult[object]{}, err
		}
		sort.Strings(tags)
		sort.Strings(comps)
		for _, f := range append(tags, comps...) {
			files = append(files, f)
			sides[f] = i
		}
	}
	if len(files) == 0 {
		return mergeResult[object]{}, fmt.Errorf("no .yaml file in %s", strings.Join(dirs, ", "))
	}
	for _, f := range files {
		doc, err := readYAML(f)
		if err != nil {
			return mergeResult[object]{}, err
		}
		name := label(f)
		side = sides[f]
		switch {
		case filepath.Base(f) == restRoot+".yaml":
			if rootDoc == nil {
				rootDoc = doc
			}
		case filepath.Base(filepath.Dir(f)) == restComponents:
			for n, v := range doc {
				addSchema(name, n, v)
			}
		default:
			p, _ := doc["paths"].(object)
			for path, item := range p {
				cur, _ := paths[path].(object)
				if cur == nil {
					cur = object{}
					paths[path] = cur
				}
				itemObj, ok := item.(object)
				if !ok {
					problems = append(problems, fmt.Sprintf("openapi: path %s in %s is not an object", path, name))
					continue
				}
				for k, v := range itemObj {
					key := path + " " + k
					switch prev, dup := cur[k]; {
					case !dup:
						cur[k] = v
						opSource[key] = name
					case isMethod(k):
						problems = append(problems, fmt.Sprintf("openapi: %s %s is defined in %s and %s", strings.ToUpper(k), path, opSource[key], name))
					case !reflect.DeepEqual(prev, v):
						problems = append(problems, fmt.Sprintf("openapi: %s of %s differs between %s and %s", k, path, opSource[key], name))
					}
				}
			}
			c, _ := doc["components"].(object)
			s, _ := c["schemas"].(object)
			for n, v := range s {
				addSchema(name, n, v)
			}
		}
	}
	merged := object{"paths": paths, "components": object{"schemas": schemas}}
	if rootDoc != nil {
		merged["openapi"], merged["info"] = rootDoc["openapi"], rootDoc["info"]
		if rc, ok := rootDoc["components"].(object); ok {
			if sec, ok := rc["securitySchemes"]; ok {
				merged["components"].(object)["securitySchemes"] = sec
			}
		}
	}
	return mergeResult[object]{Doc: merged, Problems: problems}, nil
}

// restRoundTrip compares the /v2 part of the snapshot with the merge of the
// legacy split files.
func restRoundTrip(root string) ([]string, error) {
	snap, err := readSnapshot(filepath.Join(root, restSnapshot))
	if err != nil {
		return nil, err
	}
	want, err := restExpected(snap)
	if err != nil {
		return nil, err
	}
	res, err := restMerge(filepath.Join(root, restDir))
	if err != nil {
		return nil, err
	}
	merged, problems := res.Doc, res.Problems
	wantText, err := canonicalREST(want)
	if err != nil {
		return nil, err
	}
	gotText, err := canonicalREST(normalize(merged).(object))
	if err != nil {
		return nil, err
	}
	return append(problems, diffTexts("openapi", wantText, gotText)...), nil
}

// validateREST checks the merged document: it names its OpenAPI version and
// every schema reference resolves.
func validateREST(doc object) []string {
	var problems []string
	if v, _ := doc["openapi"].(string); v == "" {
		problems = append(problems, "openapi: no root.yaml with `openapi` and `info`")
	}
	if _, ok := doc["info"].(object); !ok {
		problems = append(problems, "openapi: no `info` in root.yaml")
	}
	comps, _ := doc["components"].(object)
	schemas, _ := comps["schemas"].(object)
	refs := map[string]bool{}
	if err := schemaRefs(doc["paths"], refs); err != nil {
		problems = append(problems, "openapi: paths: "+err.Error())
	}
	if err := schemaRefs(schemas, refs); err != nil {
		problems = append(problems, "openapi: schemas: "+err.Error())
	}
	var missing []string
	for n := range refs {
		if _, ok := schemas[n]; !ok {
			missing = append(missing, n)
		}
	}
	sort.Strings(missing)
	for _, n := range missing {
		problems = append(problems, fmt.Sprintf("openapi: schema %s is referenced but defined in no file", n))
	}
	return problems
}

// canonicalREST maps each element of the document to its JSON text.
func canonicalREST(doc object) (map[string]string, error) {
	out := map[string]string{}
	put := func(key string, v any) error {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		out[key] = string(b)
		return nil
	}
	for _, k := range []string{"openapi", "info"} {
		if err := put(k, doc[k]); err != nil {
			return nil, err
		}
	}
	paths, _ := doc["paths"].(object)
	for p, v := range paths {
		if err := put("path "+p, v); err != nil {
			return nil, err
		}
	}
	comps, _ := doc["components"].(object)
	schemas, _ := comps["schemas"].(object)
	for n, v := range schemas {
		if err := put("schema "+n, v); err != nil {
			return nil, err
		}
	}
	sec, _ := comps["securitySchemes"].(object)
	for n, v := range sec {
		if err := put("securityScheme "+n, v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// restCheck validates the document merged from the new sources and the legacy files.
func restCheck(root string) ([]string, error) {
	res, err := restMerge(filepath.Join(root, restNewDir), filepath.Join(root, restDir))
	if err != nil {
		return nil, err
	}
	merged, problems := res.Doc, res.Problems
	problems = append(problems, validateREST(merged)...)
	if files, _ := filepath.Glob(filepath.Join(root, restNewDir, "*.yaml")); len(files) == 0 {
		return problems, nil
	}
	own, err := restMerge(filepath.Join(root, restNewDir))
	if err != nil {
		return nil, err
	}
	return append(problems, inputTagProblems(own.Doc)...), nil
}
