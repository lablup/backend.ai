package rules

import (
	"fmt"
	"go/ast"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/tools/go/analysis"

	"github.com/lablup/backend.ai/tools/internal/codemap"
)

// LayerImport checks the packages under internal/ against the boxes of codemap.Dir: each package
// is in exactly one box, and an import of the module stays in the box or follows a solid line
// (`imports`). A dotted line (`calls`) allows no import. The packages of the test tool layer have
// no import limit (BEP-1107). A test file is checked too and may import more (testFileImports).
// Generated files are not checked; TestEveryPackageIsInOneBox of tools/internal/codemap finds the
// box of every package, one with generated files only included.
func LayerImport() *analysis.Analyzer {
	// The data is read once a run; its place is known only from the files of a package.
	var (
		once sync.Once
		data *codemap.Map
		fail error
	)
	load := func(root string) (*codemap.Map, error) {
		once.Do(func() { data, fail = codemap.Load(filepath.Join(root, filepath.FromSlash(codemap.Dir))) })
		return data, fail
	}
	return &analysis.Analyzer{
		Name: "layerimport",
		Doc:  "reports an import the code structure figures do not have and a package in no box",
		Run: func(pass *analysis.Pass) (any, error) {
			own, ok := internalPackage(pkgDir(pass))
			checked := files(pass, false)
			if !ok || len(checked) == 0 {
				return nil, nil
			}
			root, err := moduleRoot(pass, checked[0])
			if err != nil {
				return nil, err
			}
			m, err := load(root)
			if err != nil {
				return nil, err
			}
			report(pass, layerFindings(pass, m, own, checked))
			return nil, nil
		},
	}
}

// internalPackage returns the path under internal/ of a directory or import path relative to the
// root, or false outside internal/, package internal itself included.
func internalPackage(dir string) (string, bool) {
	rel, found := strings.CutPrefix(dir, "internal/")
	return rel, found
}

func moduleRoot(pass *analysis.Pass, file *ast.File) (string, error) {
	dir := filepath.Dir(pass.Fset.Position(file.Package).Filename)
	root, found := strings.CutSuffix(dir, filepath.FromSlash(pkgDir(pass)))
	if !found {
		return "", fmt.Errorf("%s is not the directory of %s", dir, pass.Pkg.Path())
	}
	return root, nil
}

func layerFindings(pass *analysis.Pass, m *codemap.Map, own string, checked []*ast.File) []finding {
	ownBoxes := m.Of(own)
	if len(ownBoxes) != 1 {
		return []finding{{checked[0].Name.Pos(), fmt.Sprintf(
			"package internal/%s is in %d boxes %v of %s, want 1", own, len(ownBoxes), ownBoxes, codemap.Dir)}}
	}
	from, _ := m.Box(ownBoxes[0])
	if from.Layer == codemap.TestTool {
		return nil
	}
	var found []finding
	for _, file := range checked {
		inTest := isTestFile(pass, file)
		for _, spec := range file.Imports {
			rel, inModule := strings.CutPrefix(strings.Trim(spec.Path.Value, "\"`"), modulePath)
			other, ok := internalPackage(rel)
			if !inModule || !ok {
				continue
			}
			// A target in no box or in two is reported on the target itself.
			to := m.Of(other)
			if len(to) != 1 || to[0] == from.ID || slices.Contains(from.Imports, to[0]) {
				continue
			}
			if target, _ := m.Box(to[0]); inTest && testFileImports(from, target) {
				continue
			}
			found = append(found, finding{spec.Pos(), fmt.Sprintf(
				"internal/%s (box %s) imports internal/%s (box %s): no solid line in %s",
				own, from.ID, other, to[0], codemap.Dir)})
		}
	}
	return found
}

// testFileImports reports whether a test file of a package of box from may import a package of box
// to where its code files may not (BEP-1107):
//   - any test tool package;
//   - for a test of a store of a server, the shared stores of that server;
//   - for a test of an assembly package of a server, every box. A package of the API server
//     imports no runtime, its tests included;
//   - for the test of worker/historyimport, every box. The package is deprecated and goes away
//     with the history migration, and its test checks the copy through the API server history
//     store, the store of the other server.
func testFileImports(from, to codemap.Box) bool {
	switch {
	case from.ID == historyImportBox:
		return true
	case to.Layer == codemap.TestTool:
		return true
	case to.ID == sharedStoreBox(from.ID):
		return true
	// The kernel entrypoint is in the assembly layer and part of no server.
	case from.Layer != assemblyLayer || len(from.Servers) == 0:
		return false
	}
	return !slices.Contains(from.Servers, apiServer) || !slices.Contains(runtimeBoxes(), to.ID)
}

const (
	assemblyLayer    = "assembly"
	apiServer        = "api"
	historyImportBox = "historyimport"
)

// sharedStoreBox returns the box of the shared stores of the server of a store box, "" for a box
// that is no store of one server.
func sharedStoreBox(box string) string {
	switch box {
	case "store-api":
		return "store-api-shared"
	case "store-worker":
		return "store-worker-shared"
	}
	return ""
}

// runtimeBoxes are the boxes of the runtimes, which only the worker uses.
func runtimeBoxes() []string {
	return []string{"clients-kubernetes", "contracts-runtime", "providers-runtime", "old-kubernetes", "old-runtime"}
}
