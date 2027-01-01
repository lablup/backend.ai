package main

import "testing"

const listHeader = "the whole schema differs from the list of tools/dbuses/allow.go\n"

// refusal runs generate on a store package whose test runs body, and returns the error.
func refusal(t *testing.T, body string, allowed map[string][]reason) string {
	t.Helper()
	f := newFixture(t)
	f.file(storePackage, "x_test.go", testFile(body))
	if err := f.scanner().generate(allowed); err != nil {
		return err.Error()
	}
	return ""
}

func checkError(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("error =\n%s\nwant\n%s", got, want)
	}
}

func TestGenerateTakesThePackagesOfTheList(t *testing.T) {
	checkError(t, refusal(t, `q("SELECT 1 FROM users")`, nil), "")
	checkError(t, refusal(t, `q("SELECT 1 FROM pg_indexes")
	q("TRUNCATE " + name)`, map[string][]reason{storePackage: {readsCatalog, buildsName, noTable}}), "")
}

func TestGenerateRefusesAPackageNotInTheList(t *testing.T) {
	got := refusal(t, `q("SELECT 1 FROM users, user_view")
	q("TRUNCATE " + name)`, nil)
	checkError(t, got, listHeader+
		"internal/store/api/x/x_test.go:12: internal/store/api/x: not in the list: the code builds the name of a relation\n"+
		"internal/store/api/x/x_test.go:11: internal/store/api/x: not in the list: the relation user_view has no hash of its own")
}

func TestGenerateRefusesAPackageThatNeedsNoWholeSchema(t *testing.T) {
	got := refusal(t, `q("SELECT 1 FROM users")`, map[string][]reason{
		storePackage:           {buildsName},
		"internal/store/api/y": {readsFile},
	})
	checkError(t, got, listHeader+
		"internal/store/api/x/x_test.go:10: internal/store/api/x: in the list, and does not need the whole schema\n"+
		"internal/store/api/y: in the list, and not a package of the module")
}

func TestGenerateRefusesChangedReasons(t *testing.T) {
	got := refusal(t, `q("SELECT public.run() FROM users")`, map[string][]reason{storePackage: {buildsName}})
	checkError(t, got, listHeader+
		"internal/store/api/x/x_test.go:11: internal/store/api/x: its reason is not in the list: the DB function run reads tables that cannot be decided\n"+
		"internal/store/api/x/x_test.go:10: internal/store/api/x: the list has a reason that no longer holds: the code builds the name of a relation")
}

// A package whose tests make no database is named once.
func TestGenerateNamesADirectoryOnce(t *testing.T) {
	f := newFixture(t)
	f.file(storePackage, "x.go", `package x`)
	err := f.scanner().generate(map[string][]reason{storePackage: {buildsName}})
	if err == nil {
		t.Fatal("no error")
	}
	checkError(t, err.Error(), listHeader+"internal/store/api/x: in the list, and does not need the whole schema")
}
