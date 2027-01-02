package codemap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lablup/devflow/lint/layers"
)

func moduleRoot() string { return filepath.Join("..", "..", "..") }

func TestEveryPackageIsInOneBox(t *testing.T) {
	if _, err := Load(moduleRoot(), Config); err != nil {
		t.Fatal(err)
	}
	problems, err := layers.CheckModule(moduleRoot(), Config)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

// The imports the real data allows a test file and refuses, paths under internal/.
func TestImportsOfATestFile(t *testing.T) {
	m, err := Load(moduleRoot(), Config)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		from, to string
		test     bool
		want     layers.Verdict
	}{
		{"store/api/user", "store/worker/user", true, layers.Refused},
		{"store/worker/user", "store/api/user", true, layers.Refused},
		{"store/api/pipeline", "store/worker/user", true, layers.Refused},
		{"store/api/user", "store/worker/lease", true, layers.Refused},
		{"store/worker/user", "store/api/pipeline", true, layers.Refused},
		{"store/api/user", "store/api/pipeline", true, layers.Allowed},
		{"store/worker/user", "store/worker/lease", true, layers.Allowed},
		{"store/worker/user", "store/worker/lease", false, layers.Refused},
		{"store/api/user", "dbtest", true, layers.Allowed},
		{"store/api/user", "dbtest", false, layers.Refused},

		{"manager/app", "store/api/user", true, layers.Allowed},
		{"manager/app", "store/worker/user", true, layers.Allowed},
		{"manager/app", "store/worker/user", false, layers.Refused},
		{"manager/app", "storageproxy/app", true, layers.Allowed},
		{"manager/app", "storageproxy/app", false, layers.Refused},
		{"manager/app", "clients/kubernetes", true, layers.Refused},
		{"manager/app", "providers/runtime", true, layers.Refused},
		{"manager/app", "providers/runtime/docker", true, layers.Refused},
		{"manager/app", "runtime/kubernetes", true, layers.Refused},
		{"manager/app", "runtime/fake", true, layers.Refused},
		{"manager/app", "runtime/fake", false, layers.Refused},
		{"manager/roleseed", "store/api/user", true, layers.Allowed},
		{"manager/roleseed", "store/api/user", false, layers.Refused},
		{"manager/roleseed", "manager/app", true, layers.Allowed},
		{"manager/roleseed", "clients/kubernetes", true, layers.Refused},
		{"manager/roleseed", "providers/runtime", true, layers.Refused},
		{"manager/roleseed", "providers/runtime/docker", true, layers.Refused},
		{"manager/roleseed", "runtime/kubernetes", true, layers.Refused},
		{"manager/roleseed", "runtime/fake", true, layers.Refused},

		{"worker/app", "store/api/user", true, layers.Allowed},
		{"worker/app", "store/api/user", false, layers.Refused},
		{"worker/app", "api/rest/user", true, layers.Allowed},
		{"worker/app", "api/rest/user", false, layers.Refused},
		{"worker/app", "runtime/fake", true, layers.Allowed},
		{"worker/app", "providers/runtime", true, layers.Allowed},

		{"kernelentrypoint/shell", "store/api/user", true, layers.Refused},

		{"worker/historyimport", "store/api/user", true, layers.Allowed},
		{"worker/historyimport", "store/api/user", false, layers.Refused},
	}
	for _, tt := range tests {
		// Import allows a package that is in no box, so the paths must have one.
		for _, pkg := range []string{tt.from, tt.to} {
			if boxes := m.Of(pkg); len(boxes) != 1 {
				t.Fatalf("%s is in the boxes %v, want 1", pkg, boxes)
			}
		}
		if got := m.Import(tt.from, tt.to, tt.test); got != tt.want {
			t.Errorf("Import(%q, %q, %t) = %v, want %v", tt.from, tt.to, tt.test, got, tt.want)
		}
	}
}

func TestLoadReportsATextInOneLanguage(t *testing.T) {
	tests := []struct {
		name, title, label, want string
	}{
		{"both languages", "{en: a, ko: b}", "{en: a, ko: b}", ""},
		{"title", "{en: a}", "{en: a, ko: b}", "the title lacks a language"},
		{"label", "{en: a, ko: b}", "{ko: b}", "box a: the label lacks a language"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, data := range map[string]string{
				"config.yaml": "layers: [shared]\n",
				"a.yaml": "title: " + tt.title + "\nlayer: shared\nboxes:\n" +
					"  - {id: a, label: " + tt.label + ", packages: [a]}\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, err := Load(dir, "config.yaml")
			switch {
			case tt.want == "" && err != nil:
				t.Errorf("Load() = %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Errorf("Load() = %v, want %q", err, tt.want)
			}
		})
	}
}
