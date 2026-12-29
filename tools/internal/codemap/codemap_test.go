package codemap

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// docPackage is internal itself. It only documents the tree, so it is in no box.
const docPackage = "."

// packages are the directories under dir that have a Go file.
func packages(t *testing.T, dir string) []string {
	t.Helper()
	found := make(map[string]bool)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "testdata" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, err := filepath.Rel(dir, filepath.Dir(path))
		found[filepath.ToSlash(rel)] = true
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for p := range found {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

func TestEveryPackageIsInOneBox(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	m, err := Load(filepath.Join(root, "docs", "architecture", "code"))
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(root, "internal", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if filepath.Base(f) != "doc.go" {
			t.Errorf("internal/%s: package internal is in no box and holds doc.go only", filepath.Base(f))
		}
	}
	used := make(map[string]bool)
	for _, pkg := range packages(t, filepath.Join(root, "internal")) {
		if pkg == docPackage {
			continue
		}
		boxes := m.Of(pkg)
		if len(boxes) != 1 {
			t.Errorf("internal/%s is in %d boxes %v, want 1", pkg, len(boxes), boxes)
		}
		for _, id := range boxes {
			used[id] = true
		}
	}
	for _, b := range m.Boxes {
		if planned := b.State == Planned; planned == used[b.ID] {
			t.Errorf("box %s: planned is %t and has packages is %t: update its state or packages", b.ID, planned, used[b.ID])
		}
	}
}

func TestOfTakesTheHighestRank(t *testing.T) {
	m := &Map{Boxes: []Box{
		{ID: "stores", Layer: "implementation", Packages: []string{"store/**"}},
		{ID: "shared", Layer: "implementation", Packages: []string{"store/pipeline/**"}},
		{ID: "exact", Layer: "shared", Packages: []string{"store/pipeline/check"}},
		{ID: "helpers", Layer: TestTool, Packages: []string{"**/*test"}},
		{ID: "operations", Layer: "operation", Packages: []string{"api/*api"}},
		{ID: "twin", Layer: "operation", Packages: []string{"api/*api"}},
	}}
	tests := []struct {
		name string
		pkg  string
		want []string
	}{
		{"wildcard", "store/user", []string{"stores"}},
		{"longer path", "store/pipeline/internal/gen", []string{"shared"}},
		{"path itself", "store/pipeline", []string{"shared"}},
		{"exact path", "store/pipeline/check", []string{"exact"}},
		{"test helper", "store/pipeline/pipelinetest", []string{"helpers"}},
		{"two boxes of one rank", "api/userapi", []string{"operations", "twin"}},
		{"part of one element", "api/a/userapi", nil},
		{"no box", "routine", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := m.Of(tt.pkg); !slices.Equal(got, tt.want) {
				t.Errorf("Of(%q) = %v, want %v", tt.pkg, got, tt.want)
			}
		})
	}
}

func TestLoadReportsWrongData(t *testing.T) {
	const layer = "title: {en: a, ko: b}\nlayer: shared\nboxes:\n"
	const box = "  - {id: a, label: {en: a, ko: b}, packages: [a], servers: [api]"
	tests := []struct {
		name string
		data string
		want string
	}{
		{"right data", layer + box + "}\n", ""},
		{"unknown field", layer + box + ", gone: 1}\n", "field gone not found"},
		{"unknown state", layer + box + ", state: gone}\n", `unknown state "gone"`},
		{"unknown target", layer + box + ", imports: [b]}\n", `points to "b"`},
		{"one id twice", layer + box + "}\n" + box + "}\n", "used twice"},
		{"label in one language", layer + "  - {id: a, label: {en: a}}\n", "lacks a language"},
		{"unknown server of a box", layer + strings.Replace(box, "[api]", "[apis]", 1) + "}\n", `a: box a: unknown server "apis"`},
		{"unknown server of a file", "title: {en: a, ko: b}\nserver: workr\n", `a: unknown server "workr"`},
		{"neither server nor layer", "title: {en: a, ko: b}\n", "either a server or a layer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "a.yaml"), []byte(tt.data), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := Load(dir)
			switch {
			case tt.want == "" && err != nil:
				t.Errorf("Load() = %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Errorf("Load() = %v, want %q", err, tt.want)
			}
		})
	}
}
