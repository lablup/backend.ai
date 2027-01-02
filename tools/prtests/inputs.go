package main

import (
	"slices"
	"strings"
)

// comparing is a package whose tests compare code or files of other packages with a list, or a
// list or a constant of another package with their own, so a change of another package can fail
// them. tests names them; none is the whole package.
type comparing struct {
	dir   string
	tests []string
	// reads is the paths outside the package the named tests read. A whole package needs none.
	reads []string
}

// comparingTests is the tests every pull request runs. The named ones need no database.
//
// A test that compares a list or a constant of an imported package, such as
// permission.EntityTypes, the fields of a domain filter or a length limit, reads no path, so no
// check finds it: add it here.
func comparingTests() []comparing {
	return []comparing{
		{dir: "internal/api/frametest", tests: []string{"TestNameLimitEqualsTheGoConstant"}},
		{dir: "internal/api/graphql/resolver", tests: []string{"TestEveryEntityTypeAShareMayNameHasANodeLoaderOrIsExcluded", "TestEveryPermissionBitConvertsBothWays", "TestGraphQLSDLDefaultsOfUserCreateAreTheDomainDefaults", "TestInputLimitsEqualTheGoConstants", "TestMetricChartEnumsRoundTrip", "TestTargetTypeLimitEqualsTheGoConstant"}},
		{dir: "internal/api/permissionapi", tests: []string{"TestEveryBitHasANameThatParsesBack"}},
		{dir: "internal/api/rest/deploymentgroups", tests: []string{"TestAComponentHoldsFieldsOfTheCreationOfItsKind"}},
		{dir: "internal/api/rest/domains", tests: []string{"TestNameLimitEqualsTheGoConstant"}},
		{dir: "internal/api/rest/systemsessionenvirons", tests: []string{"TestValueSourcesListsTheNine"}},
		{dir: "internal/api/rest/transitionhistory", tests: []string{"TestTargetTypeLimitEqualsTheGoConstant"}},
		{dir: "internal/api/storagepolicyapi", tests: []string{"TestPermissionNamesRoundTrip"}},
		{dir: "internal/api/storageproxy", tests: []string{"TestGeneratedTypeToVerify"}},
		{dir: "internal/domain/permission"},
		{dir: "internal/domain/recipe"},
		{
			dir: "internal/manager/app",
			tests: []string{
				"TestAppConfigSeedFilesOfTheRepositoryAreValid",
				"TestEveryGeneratedInputIsValidatedWithoutPanic",
				"TestEveryPathOfTheTagsIsRouted",
				"TestEveryRESTTagHasAGeneratedServerInTheTest",
				"TestMetricPresetSeedFilesOfTheRepositoryAreValid",
				"TestRolePresetSeedFilesOfTheRepositoryAreValid",
				"TestRuntimeVariantSeedFilesOfTheRepositoryAreValid",
				"TestSchemaInputExclusionsAreGroupedByEntity",
				"TestSchemaInputsAreAccepted",
				"TestTheAuthProviderKindOfTheDomainIsTheKindOfThePlugins",
				"TestUserOwnerSeedGivesEveryOperationOnACredential",
			},
			reads: []string{"api/openapi.yaml", "internal/api/rest", "seeds/manager"},
		},
		{dir: "internal/runtime/kubernetes", tests: []string{"TestTheEnvironNameRuleOfTheDomainIsTheOneOfTheRuntime", "TestTheMountKindsOfTheContractAreThoseOfTheDomain"}},
		{dir: "internal/store/api/agent", tests: []string{"TestFilterColumns"}},
		{dir: "internal/store/api/credential", tests: []string{"TestServerTypesTakeKnownKinds"}},
		{dir: "internal/store/api/datasource", tests: []string{"TestPublicDataSourceHoldsNoSetting"}},
		{dir: "internal/store/api/devicemodel", tests: []string{"TestFilterColumns"}},
		{dir: "internal/store/api/domain", tests: []string{"TestFilterColumns", "TestRegistryFilterColumns"}},
		{dir: "internal/store/api/entityshare", tests: []string{"TestSelectTargetNamesCoversEveryEntityTypeOfAShare"}},
		{dir: "internal/store/api/idlechecker", tests: []string{"TestBindingFilterColumns", "TestFilterColumns"}},
		{dir: "internal/store/api/ingressaccesstoken", tests: []string{"TestFilterColumns"}},
		{dir: "internal/store/api/ingressfrontend", tests: []string{"TestFilterColumns", "TestIngressFilterColumns"}},
		{dir: "internal/store/api/ingressgateway", tests: []string{"TestFilterColumns"}},
		{dir: "internal/store/api/ingressgatewaygroup", tests: []string{"TestFilterColumns", "TestRelationFilterColumns"}},
		{dir: "internal/store/api/notificationrule", tests: []string{"TestRuleTypesAreTheSendersTypes"}},
		{dir: "internal/store/api/recipe", tests: []string{"TestRecipeFilterColumns"}},
		{dir: "internal/store/api/resourcegroup", tests: []string{"TestFilterColumns", "TestRelationFilterColumns", "TestStorageVolumeFilterColumns"}},
		{dir: "internal/store/api/resourcepolicy", tests: []string{"TestFilterColumns"}},
		{dir: "internal/store/api/resourcepreset", tests: []string{"TestFilterColumns"}},
		{dir: "internal/store/api/resourceslottype", tests: []string{"TestFilterColumns"}},
		{dir: "internal/store/api/storagegroup", tests: []string{"TestFilterColumns"}},
		{dir: "internal/worker/machines/artifactregistryscan", tests: []string{"TestNewChecksItsArguments"}},
		{dir: "internal/worker/machines/artifactrevision", tests: []string{"TestMachineHasAStepForEachRule"}},
		{dir: "internal/worker/machines/containerregistry", tests: []string{"TestMachineHasAStepForEachTransitionOfTheLifecycle"}},
		{dir: "internal/worker/machines/containerregistrynamespace", tests: []string{"TestMachineHasAStepForEachTransitionOfTheLifecycle"}},
		{dir: "internal/worker/machines/credential", tests: []string{"TestMachineHasAStepForEachTransitionOfTheLifecycle"}},
		{dir: "internal/worker/machines/domain", tests: []string{"TestMachineHasAStepForEachTransitionOfTheLifecycle"}},
		{dir: "internal/worker/machines/image", tests: []string{"TestMachineHasAStepForEachTransitionOfTheLifecycle"}},
		{dir: "internal/worker/machines/network", tests: []string{"TestMachineHasAStepForEachTransitionAndNoActionsWithoutARuntime"}},
		{dir: "internal/worker/machines/project", tests: []string{"TestMachineHasAStepForEachTransitionOfTheOwnedLifecycle"}},
		{dir: "internal/worker/machines/session", tests: []string{"TestMachineHasAStepForEachTransition"}},
		{dir: "internal/worker/machines/user", tests: []string{"TestMachineHasAStepForEachTransitionOfTheOwnedLifecycle"}},
		{dir: "internal/worker/machines/vfolder", tests: []string{"TestTheUserDirectoryMachineHasTheStepsAndTheActionsOfTheBEP"}},
		{dir: "internal/worker/storageproxyclient", tests: []string{"TestOperationNamesAreTheContractNames"}},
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
		{".golangci.yml", []string{"tools/lint", "tools/lint/rules", "tools/migrationdeps"}},
		{"api/graphql", []string{"tools/apischema"}},
		{"api/openapi", []string{"tools/apischema"}},
		{"deploy/k8s", []string{"internal/worker/app", "internal/worker/periodic/metricroutes"}},
		{"docs/architecture/code", []string{"tools/lint"}},
		{"doclint.yaml", []string{"tools/doclint", "tools/internal/kdoc"}},
		{"glossary/registry", []string{"tools/doclint"}},
		{"go.sum", []string{"tools/lint"}},
		{"internal/api/frametest", []string{"tools/apischema"}},
		{"internal/domain/recipe", []string{"internal/store/common/migrate"}},
		{"internal/service/metricpreset/testdata", []string{"internal/store/common/migrate"}},
		{"internal/store", []string{"internal/store/common/sql"}},
		{"internal/store/api/session/queries.sql", []string{"internal/store/common/migrate"}},
		{"internal/store/common/schema/tables.go", []string{"tools/dbschema"}},
		{"migrations", []string{
			"internal/dbtest/migrationtest", "internal/dbtest/templatedb", "internal/store/common/migrate",
			"internal/store/common/sql", "tools/dbschema", "tools/internal/migration",
		}},
		{"seeds/manager", []string{"internal/dbtest/migrationtest", "internal/store/common/migrate"}},
		{"seeds/manager/metric_preset", []string{"internal/service/metricpreset"}},
		{"sqlc.yaml", []string{"internal/store/common/sql", "tools/dbschema"}},
	}
}

// covers reports whether file is path or under it.
func covers(path, file string) bool {
	return file == path || strings.HasPrefix(file, path+"/")
}

// inputRuns returns the runs of `go test` of the tables for the changed files and of the whole
// packages of also, each as its arguments: the whole packages on one line, and the named tests with
// their packages on the next. One line for the named tests lets go test build and run their packages side by side.
func inputRuns(changes []change, also []string) [][]string {
	whole := slices.Clone(also)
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
	var tests, pkgs []string
	for _, c := range named {
		// The whole package runs its named tests.
		if !slices.Contains(whole, c.dir) {
			tests = append(tests, c.tests...)
			pkgs = append(pkgs, module+c.dir)
		}
	}
	runs := [][]string{first}
	if len(pkgs) > 0 {
		slices.Sort(tests)
		pattern := "^(" + strings.Join(slices.Compact(tests), "|") + ")$"
		runs = append(runs, append([]string{"-run", pattern}, pkgs...))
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
