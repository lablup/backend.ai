package templatedb_test

import (
	"encoding/json"
	"io/fs"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed/minimum"
	"github.com/lablup/backend.ai/internal/dbtest/templatedb"
	"github.com/lablup/backend.ai/internal/dbtest/testdb"
	"github.com/lablup/backend.ai/migrations"
)

// removePublicBindings deletes the bindings of entities to public and keeps the entities.
const removePublicBindings = `DELETE FROM public.scope_bindings WHERE scope_entity_id <> virtual_entity_id AND scope_entity_id IN (
	SELECT v.id FROM public.virtual_entities v JOIN public.global_entities g ON g.id = v.entity_id WHERE g.name = 'public');`

// The rows of dbtest/seed/minimum are rows the migrations make. Ids and times are not compared: an
// id is read as the row it names. A migration that deletes or changes one of them fails the check,
// and one that adds a row does not.
func TestTheMinimumRowsAreRowsOfTheMigrations(t *testing.T) {
	cases := map[string]struct {
		// sql is a migration after the embedded ones, none when empty.
		sql     string
		missing bool
	}{
		"the migrations": {},
		"an added row":   {sql: `INSERT INTO public.resource_slot_types (slot_name, slot_type) VALUES ('added', 'count');`},
		"a deleted row":  {sql: `DELETE FROM public.app_config_allow_list;`, missing: true},
		"a changed row":  {sql: `UPDATE public.resource_slot_types SET rank = 101 WHERE slot_name = 'cpu';`, missing: true},
		"a deleted link": {sql: removePublicBindings, missing: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rows := rowsOf(t, minimumPool(t, migrations.Files))
			migrated := rowsOf(t, migrationtest.NewFrom(t, filesWith(t, tc.sql)))
			missing := missingFrom(rows, migrated)
			if tc.missing {
				require.NotEmpty(t, missing)
			} else {
				require.Empty(t, missing)
			}
		})
	}
}

// A migration that inserts rows, into a table of the schema or a new one, does not change the rows a
// database of a query test starts with, and the sequences of the new table restart.
func TestARowAMigrationAddsIsNotAStartingRow(t *testing.T) {
	added := `INSERT INTO public.resource_slot_types (slot_name, slot_type) VALUES ('added', 'count');
INSERT INTO public.retention_policies (category, retention_period, enabled) VALUES ('logs', interval '1 day', true);
CREATE TABLE public.added_rows (id serial PRIMARY KEY);
INSERT INTO public.added_rows DEFAULT VALUES;`
	pool := minimumPool(t, filesWith(t, added))
	require.ElementsMatch(t, rowsOf(t, minimumPool(t, migrations.Files)), rowsOf(t, pool))

	var id int
	require.NoError(t, pool.QueryRow(t.Context(), `INSERT INTO added_rows DEFAULT VALUES RETURNING id`).Scan(&id))
	require.Equal(t, 1, id)
}

func TestTheNameOfATemplateChangesWithItsRows(t *testing.T) {
	name := func(rows string) string {
		t.Helper()
		tmpl, err := templatedb.WithRows(migrations.Files, rows)
		require.NoError(t, err)
		return tmpl.Name
	}
	all, err := templatedb.Of(migrations.Files)
	require.NoError(t, err)

	require.Equal(t, name(minimum.SQL()), name(minimum.SQL()))
	require.NotEqual(t, name(minimum.SQL()), name(minimum.SQL()+"SELECT 1;"))
	require.NotEqual(t, all.Name, name(minimum.SQL()))
}

// minimumPool is the database dbtest.New makes, of the migration files of files.
func minimumPool(t *testing.T, files fs.FS) *pgxpool.Pool {
	t.Helper()
	tmpl, err := templatedb.WithRows(files, minimum.SQL())
	require.NoError(t, err)
	return testdb.New(t, tmpl)
}

// filesWith is the embedded migrations, followed by one of sql when it is not empty.
func filesWith(t *testing.T, sql string) fs.FS {
	t.Helper()
	names, err := fs.Glob(migrations.Files, "*.sql")
	require.NoError(t, err)
	files := fstest.MapFS{}
	for _, name := range names {
		data, err := fs.ReadFile(migrations.Files, name)
		require.NoError(t, err)
		files[name] = &fstest.MapFile{Data: data}
	}
	if sql != "" {
		files["9000_test.sql"] = &fstest.MapFile{Data: []byte("-- +goose Up\n" + sql + "\n")}
	}
	return files
}

type row struct {
	table  string
	values map[string]any
}

// rowsOf returns every row of the database but those of goose, each as its table and its values
// without the times. The id of a row is left out, and a value that is the id of a row is replaced by
// that row.
func rowsOf(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	ctx := t.Context()
	read := func(query string, args ...any) []string {
		t.Helper()
		res, err := pool.Query(ctx, query, args...)
		require.NoError(t, err)
		out, err := pgx.CollectRows(res, pgx.RowTo[string])
		require.NoError(t, err)
		return out
	}
	tables := read(`SELECT c.relname::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'p') AND NOT c.relispartition AND n.nspname = 'public' AND c.relname <> 'goose_db_version'`)
	var rows []row
	byID := map[string]row{}
	for _, table := range tables {
		times := read(`SELECT column_name::text FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = $1 AND data_type LIKE 'timestamp%'`, table)
		for _, data := range read("SELECT to_jsonb(t)::text FROM " + pgx.Identifier{table}.Sanitize() + " t") {
			r := row{table: table}
			require.NoError(t, json.Unmarshal([]byte(data), &r.values))
			for _, column := range times {
				delete(r.values, column)
			}
			rows = append(rows, r)
			if id, ok := r.values["id"].(string); ok && uuid.Validate(id) == nil {
				byID[id] = r
				delete(r.values, "id")
			}
		}
	}
	var describe func(r row) string
	describe = func(r row) string {
		values := map[string]any{}
		for column, v := range r.values {
			if s, ok := v.(string); ok {
				if named, found := byID[s]; found {
					v = describe(named)
				}
			}
			values[column] = v
		}
		data, err := json.Marshal(values)
		require.NoError(t, err)
		return r.table + " " + string(data)
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = describe(r)
	}
	return out
}

// missingFrom returns the rows of want that have does not hold, counting each row.
func missingFrom(want, have []string) []string {
	rest := slices.Clone(have)
	var missing []string
	for _, w := range want {
		i := slices.Index(rest, w)
		if i < 0 {
			missing = append(missing, w)
			continue
		}
		rest = slices.Delete(rest, i, i+1)
	}
	return missing
}
