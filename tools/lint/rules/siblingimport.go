package rules

import (
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// SiblingImport rejects an import of the package of another entity. The packages under
// `internal/store/api/`, under `internal/store/worker/`, under
// `internal/worker/machines/` (the entities) and under `internal/domain/` (the shared
// `entity`, `query`, `patch`, `errcode`, `rbac`, `lifecycle`, `worker`, `entityext`, `resourceopts`, `metricsendpoint`, `export`, `metric`, `logquery`, `container`, `replicagroup` and `sessionvalues` excepted) are siblings.
// A test file, or a test-support package, may import the test-support package of another entity
// (`<entity>storetest` or `<entity>test` under the entity directory).
// The shared packages of `internal/store/api` (`pipeline`, `standard`, `search`, `rbac`, `audit`, `writepos`)
// and of `internal/store/worker` (`lease`, `listen`, `history`) are not.
func SiblingImport() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "siblingimport",
		Doc:  "reports an import of the package of a sibling entity",
		Run: func(pass *analysis.Pass) (any, error) {
			own, ok := entityOf(pkgDir(pass) + "/x")
			if !ok {
				return nil, nil
			}
			ownSupport := testSupport(pkgDir(pass))
			for _, file := range files(pass, false) {
				mayImportSupport := ownSupport || isTestFile(pass, file)
				for _, spec := range file.Imports {
					path := strings.Trim(spec.Path.Value, "\"`")
					rel, found := strings.CutPrefix(path, modulePath)
					if !found {
						continue
					}
					if mayImportSupport && testSupport(rel) {
						continue
					}
					if other, isEntity := entityOf(rel); isEntity && other.group == own.group && other.name != own.name {
						pass.Reportf(spec.Pos(), "import of the sibling entity package %s", path)
					}
				}
			}
			return nil, nil
		},
	}
}

// testSupport reports whether a path is a test-support package inside an entity directory: its
// last element is `<entity>test` or `<entity>storetest` (`sessionstoretest`). A subpackage whose
// name only ends in `test` (`latest`) is not one.
func testSupport(p string) bool {
	e, ok := entityOf(p)
	if !ok || strings.Count(p, "/") <= strings.Count(e.group+"/"+e.name, "/") {
		return false
	}
	last := p[strings.LastIndex(p, "/")+1:]
	return last == e.name+"test" || last == e.name+"storetest"
}

// siblingGroups lists the directories whose subdirectories are the packages of one entity each.
func siblingGroups() []string {
	return []string{"internal/store/api", "internal/store/worker", "internal/worker/machines", "internal/domain"}
}

// sharedDomain lists the subdirectories of internal/domain every entity may import.
func sharedDomain() []string {
	return []string{"entity", "query", "patch", "errcode", "rbac", "lifecycle", "worker", "entityext", "resourceopts", "metricsendpoint", "export", "metric", "logquery", "container", "replicagroup", "sessionvalues"}
}

// sharedAPIStore lists the subdirectories of internal/store/api every entity may import.
func sharedAPIStore() []string {
	return []string{"pipeline", "standard", "search", "rbac", "audit", "writepos"}
}

// sharedWorkerStore lists the subdirectories of internal/store/worker every entity may import.
func sharedWorkerStore() []string {
	return []string{"lease", "listen", "history"}
}

// entityRef names the entity package a path is in: the group directory and the entity name.
type entityRef struct{ group, name string }

// entityOf returns the entity of a slash-separated directory or import path relative to
// the root, or false when it is not inside a group.
func entityOf(p string) (entityRef, bool) {
	for _, g := range siblingGroups() {
		rest, found := strings.CutPrefix(p, g+"/")
		if !found {
			continue
		}
		name, _, _ := strings.Cut(rest, "/")
		if g == "internal/domain" && slices.Contains(sharedDomain(), name) {
			return entityRef{}, false
		}
		if g == "internal/store/api" && slices.Contains(sharedAPIStore(), name) {
			return entityRef{}, false
		}
		if g == "internal/store/worker" && slices.Contains(sharedWorkerStore(), name) {
			return entityRef{}, false
		}
		return entityRef{g, name}, name != ""
	}
	return entityRef{}, false
}
