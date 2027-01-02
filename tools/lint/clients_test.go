package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// useSrc imports path on line 3 and declares the constant name with its N.
func useSrc(path, name string) string {
	return "package p\n\nimport p \"" + path + "\"\n\nconst " + name + " = p.N\n"
}

const internalPath = "github.com/lablup/backend.ai/internal/"

// writeRealRules writes a fixture module with the `.golangci.yml` and the code structure data of
// the repository, the data changed by edit.
func writeRealRules(t *testing.T, root string, edit func(name, data string) string) {
	t.Helper()
	data, err := filepath.Glob("../../docs/architecture/code/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range data {
		raw, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, root, "docs/architecture/code/"+filepath.Base(src), edit(filepath.Base(src), string(raw)))
	}
	for src, dst := range map[string]string{"../../go.sum": "go.sum", "../../.golangci.yml": ".golangci.yml"} {
		raw, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, root, dst, string(raw))
	}
	writeFile(t, root, "go.mod", fixtureMod)
}

func writeFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// clientTargets are the packages the fixture files import, and the stubs of the modules.
func clientTargets() map[string]string {
	const pkg = "package p\n\nconst N = 1\n"
	targets := map[string]string{
		"stubs/k8s/go.mod":   "module k8s.io/stub\n\ngo 1.27\n",
		"stubs/k8s/stub.go":  "package stub\n",
		"stubs/sigs/go.mod":  "module sigs.k8s.io/stub\n\ngo 1.27\n",
		"stubs/sigs/stub.go": "package stub\n",
		"stubs/pgx/go.mod":   "module github.com/jackc/pgx/v5\n\ngo 1.27\n",
		"stubs/pgx/stub.go":  "package pgx\n\nconst N = 1\n",
	}
	for _, dir := range []string{
		"domain/widget", "domain/entity", "routine", "store/api/widget", "store/worker/widget",
		"clients/kubernetes", "clients/ldap", "api/widgetapi", "worker/machines/gadget",
	} {
		targets["internal/"+dir+"/x.go"] = pkg
	}
	// An entity store of the API server exports a store type (standardop).
	targets["internal/store/api/widget/x.go"] = pkg + "\ntype Store struct{}\n"
	return targets
}

func checkClientIssues(t *testing.T, root string, files map[string]string, want []string) {
	t.Helper()
	for name, content := range clientTargets() {
		writeFile(t, root, name, content)
	}
	for name, content := range files {
		writeFile(t, root, name, content)
	}
	got := lint(t, root)
	slices.Sort(want)
	slices.Sort(got)
	got = slices.Compact(got)
	if !slices.Equal(got, want) {
		t.Fatalf("issues differ\ngot:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// TestClientsRejected runs the real rules: a client imports no store, no operation and no DB
// driver, the API server does not import clients/kubernetes (BEP-1107) and a package is in a box.
func TestClientsRejected(t *testing.T) {
	root := t.TempDir()
	writeRealRules(t, root, func(_, data string) string { return data })
	const kubernetes = internalPath + "clients/kubernetes"
	const pgx = "github.com/jackc/pgx/v5"
	files := map[string]string{
		"internal/clients/ldap/apistore.go":     useSrc(internalPath+"store/api/widget", "A"),
		"internal/clients/ldap/workerstore.go":  useSrc(internalPath+"store/worker/widget", "B"),
		"internal/clients/ldap/apioperation.go": useSrc(internalPath+"api/widgetapi", "C"),
		"internal/clients/ldap/machine.go":      useSrc(internalPath+"worker/machines/gadget", "D"),
		"internal/clients/ldap/pgx.go":          useSrc(pgx, "E"),
		"internal/clients/ldap/sql_test.go":     "package p\n\nimport p \"database/sql\"\n\ntype T = p.DB\n",
		"internal/clients/kubernetes/pgx.go":    useSrc(pgx, "F"),
		"internal/manager/app/k.go":             useSrc(kubernetes, "G"),
		"internal/manager/app/k_test.go":        useSrc(kubernetes, "H"),
		"internal/api/widgetapi/k.go":           useSrc(kubernetes, "I"),
		"internal/nobox/x.go":                   "package p\n",
	}
	// layerimport reports the imports of the module, depguard the DB driver and the rule of api.
	want := []string{"internal/nobox/x.go:1:devflow"}
	for _, name := range []string{
		"internal/clients/ldap/apistore.go",
		"internal/clients/ldap/workerstore.go",
		"internal/clients/ldap/apioperation.go",
		"internal/clients/ldap/machine.go",
		"internal/manager/app/k.go",
		"internal/manager/app/k_test.go",
		"internal/api/widgetapi/k.go",
	} {
		want = append(want, name+":3:devflow")
	}
	for _, name := range []string{
		"internal/clients/ldap/pgx.go",
		"internal/clients/ldap/sql_test.go",
		"internal/clients/kubernetes/pgx.go",
		"internal/api/widgetapi/k.go",
	} {
		want = append(want, name+":3:depguard")
	}
	checkClientIssues(t, root, files, want)
}

// clientLines adds the solid lines BEP-1107 allows and the data has not yet, as the box of a
// client has no package. With them nothing else may reject these imports.
func clientLines(t *testing.T) func(name, data string) string {
	t.Helper()
	return func(name, data string) string {
		add := func(before, after string) {
			if !strings.Contains(data, before) {
				t.Fatalf("%s: %q is not in the data", name, before)
			}
			data = strings.Replace(data, before, after, 1)
		}
		switch name {
		case "implementation.yaml":
			for _, packages := range []string{`"clients/email/**"]`, `["clients/kubernetes/**"]`} {
				add(packages, packages+"\n    imports: [domain, domain-common, routine]")
			}
		case "assembly.yaml":
			add("imports: [reconcile, machines,", "imports: [clients-kubernetes, reconcile, machines,")
		}
		return data
	}
}

// TestClientsAllowed: a client imports domain, routine and the library of the call, and the worker
// assembly imports clients/kubernetes.
func TestClientsAllowed(t *testing.T) {
	root := t.TempDir()
	writeRealRules(t, root, clientLines(t))
	checkClientIssues(t, root, map[string]string{
		"internal/clients/ldap/domain.go":  useSrc(internalPath+"domain/widget", "A"),
		"internal/clients/ldap/entity.go":  useSrc(internalPath+"domain/entity", "B"),
		"internal/clients/ldap/routine.go": useSrc(internalPath+"routine", "C"),
		"internal/clients/ldap/library.go": "package p\n\nimport p \"github.com/google/uuid\"\n\ntype T = p.UUID\n",
		"internal/clients/kubernetes/d.go": useSrc(internalPath+"domain/widget", "D"),
		"internal/worker/app/k.go":         useSrc(internalPath+"clients/kubernetes", "E"),
	}, nil)
}
