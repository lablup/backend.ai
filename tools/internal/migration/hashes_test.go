package migration

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// The tables of hashBase: child has no foreign key yet, peek reads other, and the default of
// parent.stamp is the function stamp.
const hashBase = `-- +goose Up
CREATE FUNCTION public.stamp() RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;
CREATE TYPE public.color AS ENUM ('red');
CREATE TABLE public.parent (id int PRIMARY KEY, stamp int DEFAULT public.stamp());
CREATE TABLE public.child (id int PRIMARY KEY, parent_id int, color public.color);
CREATE TABLE public.other (id int PRIMARY KEY, note text);
CREATE INDEX ix_other_note ON public.other (note);
CREATE FUNCTION public.peek() RETURNS bigint LANGUAGE sql AS $$ SELECT count(*) FROM public.other $$;
`

func parseHashes(t *testing.T, files ...string) *Hashes {
	t.Helper()
	fsys := fstest.MapFS{}
	for i, src := range files {
		fsys[fmt.Sprintf("%04d_m.sql", i)] = &fstest.MapFile{Data: []byte(src)}
	}
	h, err := ParseHashes(fsys)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// changed returns the tables of after whose value is not the one of before.
func changed(before, after *Hashes) []string {
	var out []string
	for table, value := range after.Tables {
		if before.Tables[table] != value {
			out = append(out, table)
		}
	}
	slices.Sort(out)
	return out
}

func TestParseHashesChangedTables(t *testing.T) {
	const fk = `ALTER TABLE public.child ADD CONSTRAINT fk_parent FOREIGN KEY (parent_id) REFERENCES public.parent (id) ON DELETE RESTRICT;`
	const grow = `CREATE FUNCTION public.grow() RETURNS void LANGUAGE plpgsql AS $$ BEGIN ALTER TABLE public.other ADD COLUMN x int; END $$;`
	every := []string{"child", "other", "parent"}
	tests := []struct {
		name  string
		setup string
		next  string
		want  []string
	}{
		{name: "check", next: `ALTER TABLE public.other ADD CONSTRAINT ck CHECK (id > 0);`, want: []string{"other"}},
		{name: "drop check", setup: `ALTER TABLE public.other ADD CONSTRAINT ck CHECK (id > 0);`, next: `ALTER TABLE public.other DROP CONSTRAINT ck;`, want: []string{"other"}},
		{name: "index", next: `CREATE UNIQUE INDEX ux ON public.child (color);`, want: []string{"child"}},
		{name: "default", next: `ALTER TABLE public.other ALTER COLUMN note SET DEFAULT 'x';`, want: []string{"other"}},
		{name: "restrict foreign key", next: fk, want: []string{"child", "parent"}},
		{name: "inline foreign key", next: `ALTER TABLE public.child ADD COLUMN p int REFERENCES public.parent (id);`, want: []string{"child", "parent"}},
		{name: "drop foreign key", setup: fk, next: `ALTER TABLE public.child DROP CONSTRAINT fk_parent;`, want: []string{"child", "parent"}},
		{name: "drop column of a foreign key", setup: fk, next: `ALTER TABLE public.child DROP COLUMN parent_id;`, want: []string{"child", "parent"}},
		{name: "drop another column", setup: fk, next: `ALTER TABLE public.child DROP COLUMN color;`, want: []string{"child"}},
		{name: "drop constraint of an unknown name", setup: fk, next: `ALTER TABLE public.child DROP CONSTRAINT child_pkey;`, want: every},
		{name: "drop column of a foreign key with no column list", setup: `ALTER TABLE public.child ADD COLUMN p int REFERENCES public.parent;`,
			next: `ALTER TABLE public.child DROP COLUMN p;`, want: every},
		{name: "drop table with a foreign key", setup: fk, next: `DROP TABLE public.child;`, want: []string{"parent"}},
		{name: "drop column cascade", next: `ALTER TABLE public.parent DROP COLUMN id CASCADE;`, want: every},
		{name: "drop constraint cascade", setup: `ALTER TABLE public.other ADD CONSTRAINT uq UNIQUE (note);`, next: `ALTER TABLE public.other DROP CONSTRAINT uq CASCADE;`, want: every},
		{name: "drop table cascade", next: `DROP TABLE public.other CASCADE;`, want: []string{"child", "parent"}},
		{name: "drop index", next: `DROP INDEX public.ix_other_note;`, want: []string{"other"}},
		{name: "drop renamed index", setup: `ALTER INDEX public.ix_other_note RENAME TO ix_note;`, next: `DROP INDEX public.ix_note;`, want: []string{"other"}},
		{name: "trigger", setup: `CREATE TRIGGER t BEFORE INSERT ON public.child FOR EACH ROW EXECUTE FUNCTION public.stamp();`,
			next: `DROP TRIGGER t ON public.child;`, want: []string{"child"}},
		{name: "rename column", next: `ALTER TABLE public.other RENAME COLUMN note TO memo;`, want: []string{"other"}},
		{name: "DML", next: `INSERT INTO public.other VALUES (1); UPDATE public.other SET note = 'a'; DELETE FROM public.child; SELECT 1;
MERGE INTO public.other o USING public.child c ON o.id = c.id WHEN MATCHED THEN DELETE; SET CONSTRAINTS ALL IMMEDIATE; ANALYZE public.other;`},
		{name: "DO with DML only", next: `DO $$ BEGIN UPDATE public.other SET note = 'a'; RAISE NOTICE 'done'; END $$;`},
		{name: "temporary table", next: `CREATE TEMP TABLE pg_temp.t (id int); CREATE INDEX ON pg_temp.t (id); ALTER TABLE t ADD COLUMN a int; DROP TABLE pg_temp.t;
CREATE TEMP TABLE u ON COMMIT DROP AS SELECT 1; DROP TABLE u;`},
		{name: "drop of a lasting table after a temporary one", setup: fk, next: `CREATE TEMP TABLE tmp (id int); DROP TABLE tmp, public.child;`, want: []string{"parent"}},
		{name: "function", next: `CREATE OR REPLACE FUNCTION public.peek() RETURNS bigint LANGUAGE sql AS $$ SELECT 2 FROM public.other $$;`, want: every},
		{name: "function body in quotes", next: `CREATE OR REPLACE FUNCTION public.peek() RETURNS bigint LANGUAGE sql AS 'SELECT 0';`, want: every},
		{name: "SQL standard body", next: `CREATE FUNCTION public.std() RETURNS bigint LANGUAGE sql BEGIN ATOMIC SELECT count(*) FROM public.other; END;`, want: every},
		{name: "overload", next: `CREATE FUNCTION public.peek(a int) RETURNS int LANGUAGE sql AS $$ SELECT a $$;`, want: every},
		{name: "function of another language", next: `CREATE FUNCTION public.native() RETURNS int LANGUAGE c AS 'lib', 'f';`, want: every},
		{name: "function rename", next: `ALTER FUNCTION public.peek() RENAME TO look;`, want: every},
		{name: "enum value", next: `ALTER TYPE public.color ADD VALUE 'blue';`, want: every},
		{name: "view", next: `CREATE VIEW public.v AS SELECT id FROM public.other;`, want: every},
		{name: "trigger of a view", setup: `CREATE VIEW public.v AS SELECT id FROM public.other;`,
			next: `CREATE TRIGGER t INSTEAD OF INSERT ON public.v FOR EACH ROW EXECUTE FUNCTION public.stamp();`, want: every},
		{name: "sequence", next: `CREATE SEQUENCE public.s;`, want: every},
		{name: "comment", next: `COMMENT ON TABLE public.other IS 'x';`, want: every},
		{name: "unknown index", next: `DROP INDEX IF EXISTS public.ix_missing;`, want: every},
		{name: "unknown DDL", next: `CREATE SCHEMA extra;`, want: every},
		{name: "LIKE", next: `CREATE TABLE public.copy (LIKE public.other);`, want: []string{"child", "copy", "other", "parent"}},
		{name: "INHERITS", next: `CREATE TABLE public.sub (x int) INHERITS (public.other);`, want: []string{"child", "other", "parent", "sub"}},
		{name: "INHERIT", next: `ALTER TABLE public.child INHERIT public.other;`, want: every},
		{name: "DDL in DO", next: `DO $$ BEGIN ALTER TABLE public.other ADD COLUMN x int; END $$;`, want: every},
		{name: "EXECUTE of a format with no constant", next: `DO $$ DECLARE q text; BEGIN EXECUTE format('%s', q); END $$;`, want: every},
		{name: "unlogged table in DO", next: `DO $$ BEGIN CREATE UNLOGGED TABLE public.fast (id int); END $$;`, want: every},
		{name: "policy in DO", next: `DO $$ BEGIN CREATE POLICY p ON public.other USING (true); END $$;`, want: every},
		{name: "temporary table in DO", next: `DO $$ BEGIN CREATE TEMP TABLE tmp (id int); END $$;`, want: every},
		{name: "drop of a lasting table in DO", next: `CREATE TEMP TABLE tmp (id int); DO $$ BEGIN DROP TABLE tmp, public.other; END $$;`, want: every},
		{name: "DO of another language", next: `DO LANGUAGE plpython3u $$ pass $$;`, want: every},
		{name: "function called in DO", setup: grow, next: `DO $$ BEGIN PERFORM public.grow(); END $$;`, want: every},
		{name: "function called by a query in DO", setup: grow, next: `DO $$ BEGIN UPDATE public.other SET id = 1 WHERE public.grow() IS NULL; END $$;`, want: every},
		{name: "function called by SELECT", setup: grow, next: `SELECT public.grow();`, want: every},
		{name: "temporary function called by SELECT", setup: `CREATE FUNCTION pg_temp.f() RETURNS int LANGUAGE sql AS $$ DROP TABLE public.other; SELECT 1 $$;`,
			next: `SELECT pg_temp.f();`, want: every},
		{name: "CALL", next: `CALL public.p();`, want: every},
		{name: "function with DDL called by DML", setup: grow, next: `INSERT INTO public.other (id) SELECT 1 WHERE public.grow() IS NULL;`, want: every},
		{name: "alter constraint", setup: fk, next: `ALTER TABLE public.child ALTER CONSTRAINT fk_parent DEFERRABLE;`, want: []string{"child", "parent"}},
		{name: "alter constraint of an unknown name", next: `ALTER TABLE public.child ALTER CONSTRAINT child_fkey DEFERRABLE;`, want: every},
		{name: "function of a quoted name called by SELECT", setup: `CREATE FUNCTION public."Grow"() RETURNS void LANGUAGE sql AS $$ SELECT 1 $$;`, next: `SELECT public."Grow"();`, want: every},
		{name: "temporary view", next: `CREATE TEMP VIEW v AS SELECT 1; DROP VIEW v; CREATE VIEW pg_temp.w AS SELECT 1; DROP VIEW pg_temp.w;`},
		{name: "trigger of a temporary table", next: `CREATE TEMP TABLE t (id int); CREATE TRIGGER x BEFORE INSERT ON t FOR EACH ROW EXECUTE FUNCTION public.stamp(); DROP TRIGGER x ON t; DROP TABLE t;`},
		{name: "rename constraint", setup: fk, next: `ALTER TABLE public.child RENAME CONSTRAINT fk_parent TO fk_up;`, want: []string{"child"}},
		{name: "drop a renamed foreign key", setup: fk + ` ALTER TABLE public.child RENAME CONSTRAINT fk_parent TO fk_up;`,
			next: `ALTER TABLE public.child DROP CONSTRAINT fk_up;`, want: []string{"child", "parent"}},
		{name: "drop column of a renamed foreign key", setup: fk + ` ALTER TABLE public.child RENAME CONSTRAINT fk_parent TO fk_up;`,
			next: `ALTER TABLE public.child DROP COLUMN parent_id;`, want: []string{"child", "parent"}},
		{name: "drop a renamed check", setup: `ALTER TABLE public.other ADD CONSTRAINT ck CHECK (id > 0); ALTER TABLE public.other RENAME CONSTRAINT ck TO ck_id;`,
			next: `ALTER TABLE public.other DROP CONSTRAINT ck_id;`, want: []string{"other"}},
		{name: "PARTITION OF", next: `CREATE TABLE public.part PARTITION OF public.other FOR VALUES IN (1);`, want: every},
		{name: "drop table with a foreign key with no column list", setup: `ALTER TABLE public.child ADD COLUMN p int REFERENCES public.parent;`,
			next: `DROP TABLE public.child;`, want: []string{"other", "parent"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			setup := "-- +goose Up\n" + test.setup
			before := parseHashes(t, hashBase, setup)
			after := parseHashes(t, hashBase, setup, "-- +goose Up\n"+test.next)
			if got := changed(before, after); !slices.Equal(got, test.want) {
				t.Errorf("changed tables = %v, want %v", got, test.want)
			}
		})
	}
}

func TestParseHashesIgnoresCommentsSpaceAndDown(t *testing.T) {
	rewritten := `-- +goose Up
-- a comment
CREATE FUNCTION public.stamp()   RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;
CREATE TYPE public.color AS ENUM ('red' /* c */);
CREATE TABLE public.parent (
    id int PRIMARY KEY, -- key
    stamp int DEFAULT public.stamp());
CREATE TABLE public.child (id int PRIMARY KEY, parent_id int, color public.color);
CREATE TABLE public.other (id int PRIMARY KEY, note text);
CREATE INDEX ix_other_note ON public.other (note);
CREATE FUNCTION public.peek() RETURNS bigint LANGUAGE sql AS $$ SELECT count(*) FROM public.other $$;
-- +goose Down
DROP TABLE public.other;
`
	a, b := parseHashes(t, hashBase), parseHashes(t, rewritten)
	if a.Schema != b.Schema || !maps.Equal(a.Tables, b.Tables) {
		t.Errorf("hashes differ: %v", changed(a, b))
	}
}

func TestParseHashesFollowsTheOrder(t *testing.T) {
	const a, b = "ALTER TABLE public.other ADD COLUMN a int;", "ALTER TABLE public.other ADD COLUMN b int;"
	first := parseHashes(t, hashBase, "-- +goose Up\n"+a+b)
	second := parseHashes(t, hashBase, "-- +goose Up\n"+b+a)
	if got := changed(first, second); !slices.Equal(got, []string{"other"}) || first.Schema == second.Schema {
		t.Errorf("changed tables = %v", got)
	}
}

func TestParseHashesFollowsTables(t *testing.T) {
	base := parseHashes(t, hashBase)
	renamed := parseHashes(t, hashBase, `-- +goose Up
ALTER TABLE public.other RENAME TO moved;
CREATE INDEX ON public.moved (id);`)
	if _, ok := renamed.Tables["other"]; ok || renamed.Tables["moved"] == "" {
		t.Errorf("renamed tables = %v", slices.Sorted(maps.Keys(renamed.Tables)))
	}
	if !renamed.Functions["peek"].All {
		t.Errorf("peek names a table that was renamed: %v", renamed.Functions["peek"])
	}
	dropped := parseHashes(t, hashBase, "-- +goose Up\nDROP TABLE public.other;")
	if _, ok := dropped.Tables["other"]; ok || len(changed(base, dropped)) != 0 {
		t.Errorf("dropped tables = %v", slices.Sorted(maps.Keys(dropped.Tables)))
	}
	again := parseHashes(t, hashBase, "-- +goose Up\nDROP TABLE public.other;\nCREATE TABLE public.other (id int PRIMARY KEY, note text);")
	if got := changed(base, again); !slices.Equal(got, []string{"other"}) {
		t.Errorf("changed tables of a table made again = %v", got)
	}
}

func TestParseHashesFunctions(t *testing.T) {
	h := parseHashes(t, hashBase, `-- +goose Up
CREATE FUNCTION public.quoted() RETURNS bigint LANGUAGE sql AS 'SELECT count(*) FROM public.child';
CREATE FUNCTION public.std() RETURNS bigint LANGUAGE sql BEGIN ATOMIC SELECT count(*) FROM public.parent; END;
CREATE FUNCTION public.first() RETURNS bigint LANGUAGE plpgsql AS $$ BEGIN RETURN public.second(); END $$;
CREATE FUNCTION public.second() RETURNS bigint LANGUAGE sql AS $$ SELECT count(*) FROM public.child $$;
CREATE FUNCTION public.run(q text) RETURNS void LANGUAGE plpgsql AS $$ BEGIN EXECUTE q; END $$;
CREATE FUNCTION public.twice() RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;
CREATE FUNCTION public.twice(a int) RETURNS int LANGUAGE sql AS $$ SELECT a $$;
DROP FUNCTION public.twice(int);
CREATE FUNCTION public.named() RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;
ALTER FUNCTION public.named() RENAME TO stamped;
CREATE FUNCTION public.arrays(a int) RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;
CREATE FUNCTION public.arrays(a int[]) RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;
DROP FUNCTION public.arrays(int[]);
CREATE FUNCTION public.gone(a int) RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;
CREATE OR REPLACE FUNCTION public.gone(b integer) RETURNS int LANGUAGE sql AS $$ SELECT 2 $$;
DROP FUNCTION public.gone(int);
CREATE FUNCTION public.routine() RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;
ALTER ROUTINE public.routine() RENAME TO moved_routine;
CREATE FUNCTION public.procedural() RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;
ALTER PROCEDURE public.procedural() RENAME TO moved_procedure;
CREATE MATERIALIZED VIEW public.stored AS SELECT 1 AS a;
CREATE TABLE public.copied AS SELECT 1 AS a;
CREATE TABLE public.part PARTITION OF public.other FOR VALUES IN (1);
CREATE VIEW public.seen AS SELECT 1 AS a;
ALTER VIEW public.seen RENAME TO renamed_view;
CREATE FUNCTION public.read_stored() RETURNS int LANGUAGE sql AS $$ SELECT a FROM public.stored $$;
CREATE FUNCTION public.read_copied() RETURNS int LANGUAGE sql AS $$ SELECT a FROM public.copied $$;
CREATE FUNCTION public.read_part() RETURNS int LANGUAGE sql AS $$ SELECT id FROM public.part $$;
CREATE FUNCTION public.read_renamed() RETURNS int LANGUAGE sql AS $$ SELECT a FROM public.renamed_view $$;`)
	want := map[string]Function{
		"stamp":           {},
		"peek":            {Tables: []string{"other"}},
		"quoted":          {Tables: []string{"child"}},
		"std":             {Tables: []string{"parent"}},
		"second":          {Tables: []string{"child"}},
		"first":           {All: true},
		"run":             {All: true},
		"twice":           {All: true},
		"stamped":         {All: true},
		"arrays":          {All: true},
		"moved_routine":   {All: true},
		"moved_procedure": {All: true},
		"read_stored":     {All: true},
		"read_copied":     {All: true},
		"read_part":       {All: true},
		"read_renamed":    {All: true},
	}
	if !maps.EqualFunc(h.Functions, want, func(a, b Function) bool { return a.All == b.All && slices.Equal(a.Tables, b.Tables) }) {
		t.Errorf("functions = %v, want %v", h.Functions, want)
	}
}

func TestParseHashesRejects(t *testing.T) {
	const temporary, foreign = `has the name of a lasting relation`, `is not followed, make it in public`
	tests := []struct {
		name string
		next string
		want string
	}{
		{name: "table of another schema", next: `CREATE TABLE extra.t (id int);`, want: foreign},
		{name: "alter of a table of another schema", next: `ALTER TABLE extra.other ADD COLUMN x int;`, want: foreign},
		{name: "index of a table of another schema", next: `CREATE INDEX ON extra.other (id);`, want: foreign},
		{name: "trigger of a table of another schema", next: `DROP TRIGGER t ON extra.other;`, want: foreign},
		{name: "rename in another schema", next: `ALTER TABLE extra.other RENAME TO moved;`, want: foreign},
		{name: "move to another schema", next: `ALTER TABLE public.other SET SCHEMA extra;`, want: foreign},
		{name: "drop of a table of another schema", next: `DROP TABLE IF EXISTS extra.other;`, want: foreign},
		{name: "function of another schema", next: `CREATE FUNCTION extra.grow() RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;`, want: foreign},
		{name: "rename of a function of another schema", next: `ALTER FUNCTION extra.grow() RENAME TO shrink;`, want: foreign},
		{name: "drop of a function of another schema", next: `DROP FUNCTION IF EXISTS extra.grow();`, want: foreign},
		{name: "view of another schema", next: `CREATE VIEW extra.v AS SELECT 1;`, want: foreign},
		{name: "materialized view of another schema", next: `CREATE MATERIALIZED VIEW extra.v AS SELECT 1;`, want: foreign},
		{name: "temporary table of the name of a table", next: `CREATE TEMP TABLE other (id int); ALTER TABLE public.other ADD COLUMN x int;`, want: temporary},
		{name: "dropped temporary table of the name of a table", next: `CREATE TEMP TABLE child (id int); DROP TABLE child;`, want: temporary},
		{name: "table made after a temporary one of its name", next: `CREATE TEMP TABLE fresh (id int); CREATE TABLE public.fresh (id int);`, want: temporary},
		{name: "temporary view of the name of a table", next: `CREATE TEMP VIEW other AS SELECT 1;`, want: temporary},
		{name: "view of the name of a temporary table", next: `CREATE TEMP TABLE v (id int); CREATE VIEW public.v AS SELECT 1;`, want: temporary},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := ParseHashes(fstest.MapFS{
				"0001_base.sql": {Data: []byte(hashBase)},
				"0002_next.sql": {Data: []byte("-- +goose Up\n" + test.next)},
			})
			if err == nil || !strings.Contains(err.Error(), test.want) || !strings.Contains(err.Error(), "0002_next.sql") {
				t.Errorf("error = %v, want %q of 0002_next.sql", err, test.want)
			}
		})
	}
}

// A view and a partition have no hash of their own.
func TestParseHashesOthers(t *testing.T) {
	h := parseHashes(t, hashBase, `-- +goose Up
CREATE VIEW public.seen AS SELECT 1 AS a;
CREATE TABLE public.part PARTITION OF public.other FOR VALUES IN (1);
ALTER TABLE public.child RENAME TO kid;
ALTER TABLE public.parent RENAME TO folks;
CREATE VIEW public.parent AS SELECT 1 AS a;`)
	if want := []string{"parent", "part", "seen"}; !slices.Equal(h.Others, want) {
		t.Errorf("others = %v, want %v", h.Others, want)
	}
}

// A statement of a table that calls a function reading tables is not followed.
func TestParseHashesRejectsReadsOfADefinition(t *testing.T) {
	tests := map[string]string{
		"default":         `ALTER TABLE public.child ADD COLUMN n bigint DEFAULT public.peek();`,
		"column default":  `CREATE TABLE public.t (n bigint DEFAULT public.peek());`,
		"check":           `ALTER TABLE public.child ADD CONSTRAINT ck CHECK (public.peek() > 0);`,
		"generated":       `ALTER TABLE public.child ADD COLUMN n bigint GENERATED ALWAYS AS (public.peek()) STORED;`,
		"index":           `CREATE INDEX ON public.child ((public.peek()));`,
		"index predicate": `CREATE INDEX ON public.child (id) WHERE public.peek() > 0;`,
		"trigger":         `CREATE TRIGGER t BEFORE INSERT ON public.child FOR EACH ROW EXECUTE FUNCTION public.peek();`,
		"domain":          `CREATE DOMAIN public.d AS int CHECK (public.peek() > VALUE);`,
		"replaced later": `ALTER TABLE public.child ADD COLUMN n int DEFAULT public.stamp();
CREATE OR REPLACE FUNCTION public.stamp() RETURNS int LANGUAGE sql AS $$ SELECT count(*)::int FROM public.other $$;`,
	}
	for name, next := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ParseHashes(fstest.MapFS{
				"0001_base.sql": {Data: []byte(hashBase)},
				"0002_next.sql": {Data: []byte("-- +goose Up\n" + next)},
			})
			if err == nil || !strings.Contains(err.Error(), "which reads tables") {
				t.Errorf("error = %v, want one of a function that reads tables", err)
			}
		})
	}
}

// A statement whose names are not followed fails the generation.
func TestParseHashesRejectsStatements(t *testing.T) {
	const into, renamed = "use CREATE TABLE ... AS", "which the definition of a table calls"
	tests := map[string]struct{ next, want string }{
		"SELECT INTO":            {next: `SELECT 1 AS a INTO public.made;`, want: into},
		"SELECT INTO TEMP":       {next: `SELECT 1 AS a INTO TEMP made;`, want: into},
		"SELECT INTO of a UNION": {next: `SELECT 1 AS a INTO made UNION SELECT 2;`, want: into},
		"SELECT INTO in WITH":    {next: `WITH w AS (SELECT 1 AS a) SELECT a INTO made FROM w;`, want: into},
		"rename of a function":   {next: `ALTER FUNCTION public.stamp() RENAME TO stamped;`, want: renamed},
		"rename of a routine":    {next: `ALTER ROUTINE public.stamp() RENAME TO stamped;`, want: renamed},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ParseHashes(fstest.MapFS{
				"0001_base.sql": {Data: []byte(hashBase)},
				"0002_next.sql": {Data: []byte("-- +goose Up\n" + test.next)},
			})
			if err == nil || !strings.Contains(err.Error(), test.want) || !strings.Contains(err.Error(), "0002_next.sql") {
				t.Errorf("error = %v, want %q of 0002_next.sql", err, test.want)
			}
		})
	}
}

// lastingTriggerOrView reports whether the statement creates a trigger or a view that stays.
func lastingTriggerOrView(stmt *pg.Node) bool {
	view := stmt.GetViewStmt().GetView()
	temporary := view.GetSchemaname() == "pg_temp" || view.GetRelpersistence() == "t"
	materialized := stmt.GetCreateTableAsStmt().GetObjtype() == pg.ObjectType_OBJECT_MATVIEW
	return stmt.GetCreateTrigStmt() != nil || view != nil && !temporary || materialized
}

func TestLastingTriggerOrView(t *testing.T) {
	tests := map[string]bool{
		`CREATE VIEW public.v AS SELECT 1;`:                                                    true,
		`CREATE TEMP VIEW v AS SELECT 1;`:                                                      false,
		`CREATE TEMPORARY VIEW v AS SELECT 1;`:                                                 false,
		`CREATE TEMP VIEW pg_temp.v AS SELECT 1;`:                                              false,
		`CREATE TABLE public.t (id int);`:                                                      false,
		`CREATE MATERIALIZED VIEW public.m AS SELECT 1;`:                                       true,
		`CREATE TRIGGER x BEFORE INSERT ON public.t FOR EACH ROW EXECUTE FUNCTION public.f();`: true,
	}
	for src, want := range tests {
		err := upStatements(fstest.MapFS{"0001_a.sql": {Data: []byte(src)}}, func(stmt *pg.Node) error {
			if got := lastingTriggerOrView(stmt); got != want {
				t.Errorf("%s: %v, want %v", src, got, want)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// The hash file has no line for a trigger or a view, so a reader of it cannot follow one.
func TestMigrationsHaveNoTriggerOrView(t *testing.T) {
	err := upStatements(os.DirFS("../../../migrations"), func(stmt *pg.Node) error {
		if lastingTriggerOrView(stmt) {
			return errors.New("add the tables it reads to table_hashes.txt (tools/dbschema) before adding a trigger or a view")
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
}

// The files of this repository give a value to the tables the schema package has.
func TestParseHashesOfTheMigrations(t *testing.T) {
	fsys := os.DirFS("../../../migrations")
	h, err := ParseHashes(fsys)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := ParseTables(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := slices.Sorted(maps.Keys(h.Tables)), slices.Sorted(maps.Keys(tables)); !slices.Equal(got, want) {
		t.Errorf("tables = %v, want %v", got, want)
	}
	for _, s := range h.AllTables {
		t.Log(s.File, s.SQL)
	}
}
