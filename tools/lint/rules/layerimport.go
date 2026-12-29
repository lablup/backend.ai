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

// codemapDir holds the data of the code structure figures, relative to the module root.
const codemapDir = "docs/architecture/code"

// LayerImport checks the packages under internal/ against the boxes of codemapDir: each package
// is in exactly one box, and an import of the module stays in the box or follows a solid line
// (`imports`). A dotted line (`calls`) allows no import. The packages of the test tool layer have
// no import limit (BEP-1107). Test files are not checked.
func LayerImport() *analysis.Analyzer {
	// The data is read once a run; its place is known only from the files of a package.
	var (
		once sync.Once
		data *codemap.Map
		fail error
	)
	load := func(root string) (*codemap.Map, error) {
		once.Do(func() { data, fail = codemap.Load(filepath.Join(root, filepath.FromSlash(codemapDir))) })
		return data, fail
	}
	return &analysis.Analyzer{
		Name: "layerimport",
		Doc:  "reports an import the code structure figures do not have and a package in no box",
		Run: func(pass *analysis.Pass) (any, error) {
			own, ok := internalPackage(pkgDir(pass))
			checked := files(pass, true)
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
			report(pass, layerFindings(m, own, checked))
			return nil, nil
		},
	}
}

// internalPackage returns the path under internal/ of a directory or import path relative to the
// root, or false outside internal/ and for package internal itself.
func internalPackage(dir string) (string, bool) {
	rel, found := strings.CutPrefix(dir, "internal/")
	return rel, found && rel != codemap.DocPackage
}

func moduleRoot(pass *analysis.Pass, file *ast.File) (string, error) {
	dir := filepath.Dir(pass.Fset.Position(file.Package).Filename)
	root, found := strings.CutSuffix(dir, filepath.FromSlash(pkgDir(pass)))
	if !found {
		return "", fmt.Errorf("%s is not the directory of %s", dir, pass.Pkg.Path())
	}
	return root, nil
}

func layerFindings(m *codemap.Map, own string, checked []*ast.File) []finding {
	ownBoxes := m.Of(own)
	if len(ownBoxes) != 1 {
		return []finding{{checked[0].Name.Pos(), fmt.Sprintf(
			"package internal/%s is in %d boxes %v of %s, want 1", own, len(ownBoxes), ownBoxes, codemapDir)}}
	}
	from, _ := m.Box(ownBoxes[0])
	if from.Layer == codemap.TestTool {
		return nil
	}
	var found []finding
	for _, file := range checked {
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
			found = append(found, finding{spec.Pos(), fmt.Sprintf(
				"internal/%s (box %s) imports internal/%s (box %s): no solid line in %s",
				own, from.ID, other, to[0], codemapDir)})
		}
	}
	return found
}
