// Package codemap reads the data of the code structure figures (docs/architecture/code) and finds
// the box of a package. tools/figure draws them; the rules of the data are in
// docs/architecture/AGENTS.md.
package codemap

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Dir holds the data files, relative to the module root.
const Dir = "docs/architecture/code"

// Text is one text in both languages.
type Text struct {
	EN string `yaml:"en"`
	KO string `yaml:"ko"`
}

// The states of a box. A box of code that exists and stays has none.
const (
	Planned    = "planned"
	Deprecated = "deprecated"
)

// TestTool is the layer of the helpers of tests. Its boxes come before every other box.
const TestTool = "testtool"

// Layers returns the layers from the top one to the bottom one.
func Layers() []string {
	return []string{"assembly", "entry", "operation", "implementation", "shared", "storageproxy", TestTool}
}

// servers returns the names of the servers.
func servers() []string { return []string{"api", "worker", "storageproxy"} }

// Box is a set of packages of one layer.
type Box struct {
	ID    string `yaml:"id"`
	Label Text   `yaml:"label"`
	// Packages are paths under internal/. `*` stands for a part of one element, `**` for any
	// number of elements.
	Packages []string `yaml:"packages"`
	// Servers are the servers that use the packages: api, worker, storageproxy.
	Servers []string `yaml:"servers"`
	State   string   `yaml:"state"`
	// Imports are the boxes the packages may import.
	Imports []string `yaml:"imports"`
	// Calls are the boxes the packages call through a port, without an import.
	Calls []string `yaml:"calls"`
	Layer string   `yaml:"-"`
	// File is the name of the data file of the box.
	File string `yaml:"-"`
}

// File is one data file: the figure of a server (1 depth) or of a layer (2 depth).
type File struct {
	Name   string `yaml:"-"`
	Title  Text   `yaml:"title"`
	Server string `yaml:"server"`
	Layer  string `yaml:"layer"`
	Boxes  []Box  `yaml:"boxes"`
}

// Map is the data of all the files of a directory.
type Map struct {
	Files []File
	// Boxes are the boxes of the layer files, in the order of Layers.
	Boxes []Box
}

// Load reads and checks every data file of dir.
func Load(dir string) (*Map, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no data file in %s", dir)
	}
	m := &Map{}
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		dec.KnownFields(true)
		f := File{Name: strings.TrimSuffix(filepath.Base(p), ".yaml")}
		if err := dec.Decode(&f); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
		m.Files = append(m.Files, f)
	}
	for _, layer := range Layers() {
		for _, f := range m.Files {
			if f.Layer != layer {
				continue
			}
			for _, b := range f.Boxes {
				b.Layer, b.File = layer, f.Name
				m.Boxes = append(m.Boxes, b)
			}
		}
	}
	return m, m.check()
}

// Checksum returns a hash of the names and contents of the data files of dir.
func Checksum(dir string) (string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", fmt.Errorf("no data file in %s", dir)
	}
	sum := sha256.New()
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			return "", err
		}
		// The length keeps the bytes of one file apart from the name of the next.
		sum.Write(fmt.Appendf(nil, "%s %d\n", filepath.Base(p), len(raw)))
		sum.Write(raw)
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// Box returns the box of the id.
func (m *Map) Box(id string) (Box, bool) {
	i := slices.IndexFunc(m.Boxes, func(b Box) bool { return b.ID == id })
	if i < 0 {
		return Box{}, false
	}
	return m.Boxes[i], true
}

func (m *Map) check() error {
	var problems []error
	add := func(where, format string, args ...any) {
		problems = append(problems, fmt.Errorf("%s: "+format, append([]any{where}, args...)...))
	}
	seen := make(map[string]bool)
	for _, f := range m.Files {
		if (f.Server == "") == (f.Layer == "") {
			add(f.Name, "has either a server or a layer")
		}
		if f.Server != "" && !slices.Contains(servers(), f.Server) {
			add(f.Name, "unknown server %q", f.Server)
		}
		if f.Layer != "" && !slices.Contains(Layers(), f.Layer) {
			add(f.Name, "unknown layer %q", f.Layer)
		}
		if f.Title.EN == "" || f.Title.KO == "" {
			add(f.Name, "the title lacks a language")
		}
	}
	for _, b := range m.Boxes {
		if b.ID == "" || seen[b.ID] {
			add(b.ID, "the id is empty or used twice")
		}
		seen[b.ID] = true
		if b.Label.EN == "" || b.Label.KO == "" {
			add(b.ID, "the label lacks a language")
		}
		if b.State != "" && b.State != Planned && b.State != Deprecated {
			add(b.ID, "unknown state %q", b.State)
		}
		for _, s := range b.Servers {
			if !slices.Contains(servers(), s) {
				add(b.File, "box %s: unknown server %q", b.ID, s)
			}
		}
		for _, p := range b.Packages {
			if _, err := path.Match(p, ""); err != nil {
				add(b.ID, "bad pattern %q", p)
			}
		}
		for _, to := range slices.Concat(b.Imports, b.Calls) {
			if _, ok := m.Box(to); !ok {
				add(b.ID, "points to %q, which is no box", to)
			}
		}
	}
	return errors.Join(problems...)
}

// rank orders the patterns that match one package: a test helper, then an exact path, then the
// longer path before the first wildcard.
type rank struct {
	testTool, exact bool
	prefix          int
}

func (r rank) compare(o rank) int {
	for _, c := range [][2]bool{{r.testTool, o.testTool}, {r.exact, o.exact}} {
		if c[0] != c[1] {
			if c[0] {
				return 1
			}
			return -1
		}
	}
	return r.prefix - o.prefix
}

// Of returns the boxes of the package, a path under internal/: those whose pattern ranks highest.
// The data is right when there is exactly one.
func (m *Map) Of(pkg string) []string {
	var out []string
	var best rank
	for _, b := range m.Boxes {
		for _, p := range b.Packages {
			if !match(strings.Split(p, "/"), strings.Split(pkg, "/")) {
				continue
			}
			prefix, _, wild := strings.Cut(p, "*")
			r := rank{testTool: b.Layer == TestTool, exact: !wild, prefix: len(prefix)}
			switch c := r.compare(best); {
			case len(out) == 0 || c > 0:
				out, best = []string{b.ID}, r
			case c == 0 && !slices.Contains(out, b.ID):
				out = append(out, b.ID)
			}
		}
	}
	return out
}

// match is true when the elements of the package match those of the pattern.
func match(pattern, pkg []string) bool {
	if len(pattern) == 0 {
		return len(pkg) == 0
	}
	if pattern[0] == "**" {
		for i := range len(pkg) + 1 {
			if match(pattern[1:], pkg[i:]) {
				return true
			}
		}
		return false
	}
	if len(pkg) == 0 {
		return false
	}
	ok, err := path.Match(pattern[0], pkg[0])
	return err == nil && ok && match(pattern[1:], pkg[1:])
}
