package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// writeModule writes a module of the path of this one. imports maps a file to the packages of
// the module it imports.
func writeModule(t *testing.T, imports map[string][]string) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod":          "module " + strings.TrimSuffix(module, "/") + "\n\ngo 1.27\n",
		"migrations/m.go": "package migrations\n",
	}
	for name, dirs := range imports {
		src := "package " + filepath.Base(filepath.Dir(name))
		if strings.HasSuffix(name, "_ext_test.go") {
			src += "_test"
		}
		src += "\n"
		for _, dir := range dirs {
			src += "\nimport _ \"" + module + dir + "\""
		}
		if strings.HasPrefix(name, "tests/") {
			src = "//go:build integration\n\n" + src
		}
		files[name] = src + "\n"
	}
	for name, src := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestCheck(t *testing.T) {
	// The tests of internal/store reach the migrations through internal/dbtest.
	base := map[string][]string{
		"internal/dbtest/d.go":     {"migrations"},
		"internal/store/s.go":      nil,
		"internal/store/s_test.go": {"internal/dbtest"},
	}
	temporary := entry{pkg: "internal/dbtest", direct: true, through: true}
	applies := entry{pkg: "internal/applies", direct: true}
	cases := []struct {
		name    string
		files   map[string][]string // added to base, or replacing a file of it
		entries []entry
		want    []string // the start of each problem
	}{
		{
			name:    "a dependency through the temporary entry is allowed",
			entries: []entry{temporary},
		},
		{
			name: "another path fails with the temporary entry",
			files: map[string][]string{
				"internal/applies/a.go": {"migrations"},
				"internal/store/s.go":   {"internal/applies"},
				"internal/api/a.go":     {"internal/store"},
			},
			entries: []entry{temporary, applies},
			want: []string{
				"internal/api depends on the migrations: internal/api -> internal/store -> internal/applies -> migrations.",
				"internal/store depends on the migrations: internal/store -> internal/applies -> migrations.",
			},
		},
		{
			name:    "a direct import of a test file fails",
			files:   map[string][]string{"internal/store/s_ext_test.go": {"migrations"}},
			entries: []entry{temporary},
			want:    []string{"internal/store depends on the migrations: internal/store_test -> migrations."},
		},
		{
			name: "a test file with the integration tag counts",
			files: map[string][]string{
				"internal/applies/a.go": {"migrations"},
				"tests/e2e/e_test.go":   {"internal/applies"},
			},
			entries: []entry{temporary, applies},
			want:    []string{"tests/e2e depends on the migrations: tests/e2e -> internal/applies -> migrations."},
		},
		{
			name:    "an entry of a package without the dependency fails",
			files:   map[string][]string{"internal/api/a.go": nil},
			entries: []entry{temporary, {pkg: "internal/api"}},
			want:    []string{"delete the entry of internal/api from tools/migrationdeps/allowed.go: it does not depend"},
		},
		{
			name:    "an entry the temporary entry covers fails",
			entries: []entry{temporary, {pkg: "internal/store"}},
			want:    []string{"delete the entry of internal/store from tools/migrationdeps/allowed.go: it depends on the migrations only through"},
		},
		{
			name:    "the temporary entry fails when nothing depends through it",
			files:   map[string][]string{"internal/dbtest/d.go": nil},
			entries: []entry{temporary},
			want:    []string{"delete the entry of internal/dbtest from tools/migrationdeps/allowed.go"},
		},
		{
			name: "two temporary entries are both in use",
			files: map[string][]string{
				"internal/other/o.go":    {"migrations"},
				"internal/api/a_test.go": {"internal/other"},
				"internal/api/a.go":      nil,
			},
			entries: []entry{temporary, {pkg: "internal/other", direct: true, through: true}},
		},
		{
			name: "one of two temporary entries is not used",
			files: map[string][]string{
				"internal/other/o.go": {"internal/dbtest"},
			},
			entries: []entry{temporary, {pkg: "internal/other", through: true}},
			want:    []string{"delete the entry of internal/other from tools/migrationdeps/allowed.go: no package needs it"},
		},
		{
			// internal/z imports internal/y and the external test of y imports z, so z is compiled
			// again with the test files of y.
			name: "a package compiled again for the test of another one does not count",
			files: map[string][]string{
				"internal/applies/a.go":    {"migrations"},
				"internal/y/y.go":          nil,
				"internal/y/y_test.go":     {"internal/applies"},
				"internal/y/y_ext_test.go": {"internal/z"},
				"internal/z/z.go":          {"internal/y"},
			},
			entries: []entry{temporary, applies, {pkg: "internal/y"}},
		},
		{
			name:    "a wrong direct field fails",
			entries: []entry{{pkg: "internal/dbtest", through: true}},
			want:    []string{"internal/dbtest imports the migrations: true."},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := maps.Clone(base)
			maps.Copy(files, tc.files)
			g, err := listGraph(t.Context(), writeModule(t, files))
			if err != nil {
				t.Fatal(err)
			}
			got := check(g, tc.entries)
			t.Log(strings.Join(got, "\n"))
			if !slices.EqualFunc(got, tc.want, strings.HasPrefix) {
				t.Fatalf("problems differ\ngot:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}

// The depguard rule `migrations` rejects a direct import outside the entries with `direct`.
func TestDepguardExclusions(t *testing.T) {
	data, err := os.ReadFile("../../.golangci.yml")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Linters struct {
			Settings struct {
				Depguard struct {
					Rules map[string]struct{ Files []string }
				}
			}
		}
	}
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, e := range allowed() {
		if e.direct {
			want = append(want, "!${base-path}/"+e.pkg+"/*.go")
		}
	}
	got := slices.DeleteFunc(config.Linters.Settings.Depguard.Rules["migrations"].Files, func(f string) bool {
		return f == "$all"
	})
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("the exclusions of the depguard rule `migrations` differ from the `direct` entries of allowed.go\ngot:\n  %s\nwant:\n  %s",
			strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestEntries(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range allowed() {
		if e.reason == "" || seen[e.pkg] {
			t.Errorf("%s: an entry has a reason and is listed once", e.pkg)
		}
		seen[e.pkg] = true
	}
}
