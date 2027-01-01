package main

import (
	"slices"
	"strings"
)

// comparing is a package whose tests compare code or files of other directories with a list, so a
// change of another package can fail them. tests names them; none is the whole package.
type comparing struct {
	dir   string
	tests []string
}

// comparingTests is the tests every pull request runs. The ones of internal/manager/app need no
// database.
func comparingTests() []comparing {
	return []comparing{
		{dir: "internal/domain/permission"},
		{dir: "internal/domain/recipe"},
		{dir: "internal/manager/app", tests: []string{
			"TestAppConfigSeedFilesOfTheRepositoryAreValid",
			"TestEveryGeneratedInputIsValidatedWithoutPanic",
			"TestEveryPathOfTheTagsIsRouted",
			"TestEveryRESTTagHasAGeneratedServerInTheTest",
			"TestMetricPresetSeedFilesOfTheRepositoryAreValid",
			"TestRolePresetSeedFilesOfTheRepositoryAreValid",
			"TestRuntimeVariantSeedFilesOfTheRepositoryAreValid",
			"TestSchemaInputExclusionsAreGroupedByEntity",
			"TestSchemaInputsAreAccepted",
			"TestUserOwnerSeedGivesEveryOperationOnACredential",
		}},
		{dir: "tools/figure"},
		{dir: "tools/internal/codemap"},
		{dir: "tools/lint/rules"},
		{dir: "tools/prtests"},
	}
}

// pathInput is a file or directory, and the packages whose tests read it from outside.
type pathInput struct {
	path string
	dirs []string
}

// pathInputs is the packages a pull request runs when it changes an input of their tests.
func pathInputs() []pathInput {
	return []pathInput{
		{".golangci.yml", []string{"tools/lint", "tools/migrationdeps"}},
		{"api/graphql", []string{"tools/apischema"}},
		{"api/openapi", []string{"tools/apischema"}},
		{"api/openapi.yaml", []string{"internal/manager/app"}},
		{"deploy/k8s", []string{"internal/worker/app"}},
		{"doclint.yaml", []string{"tools/doclint", "tools/internal/kdoc"}},
		{"glossary/registry", []string{"tools/doclint"}},
		{"go.sum", []string{"tools/lint"}},
		{"internal/api/frametest", []string{"tools/apischema"}},
		{"internal/api/rest", []string{"internal/manager/app"}},
		{"internal/domain/recipe", []string{"internal/store/common/migrate"}},
		{"internal/service/metricpreset/testdata", []string{"internal/store/common/migrate"}},
		{"internal/store", []string{"internal/store/common/sql"}},
		{"internal/store/common/schema/tables.go", []string{"tools/dbschema"}},
		{"migrations", []string{
			"internal/dbtest/migrationtest", "internal/dbtest/templatedb", "internal/store/common/migrate",
			"internal/store/common/sql", "tools/dbschema", "tools/internal/migration",
		}},
		{"seeds/manager", []string{
			"internal/dbtest/migrationtest", "internal/manager/app", "internal/store/common/migrate",
		}},
		{"seeds/manager/metric_preset", []string{"internal/service/metricpreset"}},
		{"sqlc.yaml", []string{"internal/store/common/sql", "tools/dbschema"}},
	}
}

// covers reports whether file is path or under it.
func covers(path, file string) bool {
	return file == path || strings.HasPrefix(file, path+"/")
}

// inputRuns returns the runs of `go test` of the tables for the changed files, each as its
// arguments: the whole packages on one line, then one line for each package with named tests.
func inputRuns(changes []change) [][]string {
	var whole []string
	for _, in := range pathInputs() {
		if slices.ContainsFunc(changes, func(c change) bool { return covers(in.path, c.path) }) {
			whole = append(whole, in.dirs...)
		}
	}
	var named []comparing
	for _, c := range comparingTests() {
		if c.tests == nil {
			whole = append(whole, c.dir)
		} else {
			named = append(named, c)
		}
	}
	slices.Sort(whole)
	whole = slices.Compact(whole)

	first := make([]string, 0, len(whole))
	for _, dir := range whole {
		first = append(first, module+dir)
	}
	runs := [][]string{first}
	for _, c := range named {
		// The whole package runs its named tests.
		if !slices.Contains(whole, c.dir) {
			runs = append(runs, []string{"-run", "^(" + strings.Join(c.tests, "|") + ")$", module + c.dir})
		}
	}
	return runs
}

// everyInput is a change of every input, for a commit whose base cannot be compared.
func everyInput() []change {
	var out []change
	for _, in := range pathInputs() {
		out = append(out, change{path: in.path})
	}
	return out
}
