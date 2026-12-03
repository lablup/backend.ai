package rules

import "golang.org/x/tools/go/analysis"

// BlankImport rejects `import _ "pkg"` in every file, a main package and a test file included.
func BlankImport() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "blankimport",
		Doc:  "reports a blank import",
		Run: func(pass *analysis.Pass) (any, error) {
			for _, file := range files(pass, false) {
				for _, spec := range file.Imports {
					if spec.Name != nil && spec.Name.Name == "_" {
						pass.Reportf(spec.Pos(), "blank import %s", spec.Path.Value)
					}
				}
			}
			return nil, nil
		},
	}
}
