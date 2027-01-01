package main

// allowed lists the packages that may depend on the migrations.
func allowed() []entry {
	return []entry{
		{
			pkg:     "internal/dbtest/allmigrations",
			reason:  "temporary: the store packages whose registered tables do not decide alone when their tests run again; delete it when all do",
			direct:  true,
			through: true,
		},

		// The product applies the migrations.
		{pkg: "internal/store/common/migrate", reason: "applies the migrations to a database", direct: true},
		{pkg: "internal/manager/app", reason: "migrates the database when the Manager starts"},
		{pkg: "cmd/manager", reason: "the Manager binary, through internal/manager/app"},

		// Tools that read the files.
		{pkg: "tools/dbschema", reason: "its test files import the migrations", direct: true},
		{pkg: "tools/dbtemplate", reason: "builds the template database of the query tests", direct: true},
		{pkg: "tools/v1db", reason: "compares the schema after the migrations with the two v1 databases", direct: true},

		// Tests of the migrations, and tests that run the product on an installed database.
		{pkg: "internal/dbtest/migrationtest", reason: "gives a test the database of an installation", direct: true},
		{pkg: "internal/dbtest/templatedb", reason: "its test builds a template from the migrations", direct: true},
		{pkg: "internal/api/graphql/resolver", reason: "its tests run on an installed database"},
		{pkg: "internal/api/rest/datasources", reason: "its tests run on an installed database"},
		{pkg: "internal/api/rest/domains", reason: "its tests run on an installed database"},
		{pkg: "internal/datasourceplugin/datasourceplugintest", reason: "its tests run on an installed database"},
		{pkg: "internal/worker/app", reason: "its tests run the Manager worker on an installed database"},
		{pkg: "internal/worker/historyimport", reason: "its tests run on an installed database"},
		{pkg: "tests/integration", reason: "runs the servers on an installed database"},
	}
}
