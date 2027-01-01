# migrations: Guardrails

Read [docs/upgrade.md](docs/upgrade.md) before you upgrade a database, and when a migration needs stopped processes or table grants, stops on data or loses data.

Update `docs/upgrade.md` in the same change when you add a migration that needs stopped processes, stops on data or cannot be undone.

## Files and the order they apply

- A migration is a `*.sql` file in this directory, named `NNNN_name.sql` (a four-digit number, an underscore, a name). The number is the goose version.
- Add the next change as the next number. Do not reuse or renumber a number.
- Do not edit `0001_initial_schema.sql`. Add a schema change as a new file.
- The goose markers of `0001_initial_schema.sql` are the only addition to the statements of the dump.
- Every file starts its Up section with `-- +goose Up`. Do not write a Down section.
- goose splits a file into statements at a line-ending `;`.
- Wrap a statement that holds a `;` inside its body (a function with `$$`) in `-- +goose StatementBegin` and `-- +goose StatementEnd`.
- Qualify every name with its schema (`public.`). `0001_initial_schema.sql` sets an empty `search_path` on the session.
- `migrations.go` embeds `*.sql` of this directory. Do not put a migration file outside this directory.

## Conversions

- Keep DDL in top-level statements: `tools/internal/migration` (used by `tools/dbschema` and `tools/figure`) reads only the statements, not a `DO` block.
- In `internal/store/common/schema/table_hashes.txt`, only `CREATE TABLE`, `ALTER TABLE`, an index, `DROP TABLE` and a trigger change the value of one table. A function, a view, a type, a `DO` block with DDL and every other statement change every table.
- `go generate` rejects: a table, view or function outside `public`, a temporary relation named like a lasting one, `SELECT INTO` (use `CREATE TABLE ... AS`), a table definition calling a function that reads tables, and renaming a function it calls.
- DML that calls no function, `SET` and a temporary table change no value of it.
- A `DO` block holds data checks and data conversions. A helper function or table is `pg_temp.`, and a temporary table is `ON COMMIT DROP`.
- When a conversion cannot keep a value, `RAISE EXCEPTION` naming the row.
- When a row or a value is left out, `RAISE NOTICE` with its count. `migrate.Open` logs the notices.
- Drop a partial unique index that tests a status value before the `UPDATE` that changes the value.

## Permission graph

- A database moved from `main` may already hold graph nodes and edges. Add them with `ON CONFLICT DO NOTHING`.
- A new entity gets its node, the self edges, the edges of the scope its `created_in` names and the relation edges of its bindings.
- Do not update a node to rename its entity type: shares refer to it by type and id with no `ON UPDATE`.
- To rename the type, add the node of the new type, move the edges, shares, roles, labels and fields to it, and delete the old node (`0047_metric_presets.sql`).

## Links between entities

- Keep a value that points to another entity in an FK column or a relation table. Do not put the id or the name of another entity in an array column or in JSONB.
- A short list of values that point to no entity may be an array column.
- Place a link by its shape:

| Link | Where |
|---|---|
| 1:1 | An FK column on the dependent table with a UNIQUE constraint on it. When both rows have the same lifetime, make it a column of the same table |
| 1:n | An FK column (`<target>_id`) on the n side and an index on it |
| m:n | A relation table `<entity>_<entity>_relations`: the two FK columns, a primary key of both columns and an index on the second column. A value of the link is a column of this table |
| m:n with several entity types on one side | A relation table `entity_<entity>_relations`: the FK column of `<entity>`, `entity_type` and `entity_id` with a composite FK to `virtual_entities` and a CHECK of the types it takes, a primary key of the three and an index on `(entity_type, entity_id)` |

- A column of `0001_initial_schema.sql` that breaks this rule (an array such as `domains.allowed_docker_registries`) moves to a relation table and is then dropped.

## Order indexes

- An order field of a search has an index that serves it. `searchtest.CheckOrderIndexes` checks the stores.
- An order field that has none gets `ix_<table>_<column>` on `(<column>, id)`.
- A nullable column that sorts NULL last in both directions also has `ix_<table>_<column>_desc` on `(<column> DESC NULLS LAST, id DESC)`.
- A table with no `id` column ends the index with its key (`role_user_relations`, `idle_checker_bindings`).
- An order that an index of another shape already serves keeps that index.
- The orders of the model deployment search by a column of the joined `deployments` row have no index on `model_deployments`.

## Machines

- A table with `state` and `desired_state` and no Machine gets an unbuilt slot in `internal/worker/app/machine_<entity>.go`, listed in `machineSlots` of `machines.go`.
- `internal/worker/app/reconcile_test.go` checks the slots against the tables.

## Entity extension settings

An entity row that selects an entity extension by name (BEP-1096, `internal/domain/entityext/AGENTS.md`) takes these columns:

```sql
<entity extension name column> varchar NOT NULL,
settings jsonb NOT NULL DEFAULT '{}',
secret text NULL,  -- only on an entity that has an entity extension taking secrets
CONSTRAINT ck_<table>_settings_object CHECK (jsonb_typeof(settings) = 'object'),
CONSTRAINT ck_<table>_settings_size CHECK (octet_length(settings::text) <= 8192)

CREATE INDEX ix_<table>_settings ON public.<table> USING gin (settings jsonb_path_ops);
```

- The name column keeps the name of the entity (`type`, `driver`). The DB checks neither the name nor the shape of `settings`.
- The size limit is `entityext.MaxSettingsSize`, counted in the jsonb text form. Do not write another number.
- `db.TranslateError` gives the two CHECKs a message by the suffix of the constraint name (`_settings_object`, `_settings_size`).
- A column named `config` (`data_sources.config`) takes the same CHECKs with the suffixes `_config_object` and `_config_size`.
- One GIN index serves every query key. Add no index per key. A key that needs a range, a sort or a uniqueness is a normal column.
- Several entity extension slots in one row use `<slot>` and `<slot>_settings` and a CHECK and an index per slot.

## Tests

- `tools/dbtemplate`, which `internal/dbtest` runs, builds the template database from the same files as production, then keeps the rows of `internal/dbtest/seed/minimum` only.
- A migration that deletes or changes one of those rows changes `internal/dbtest/seed/minimum` in the same PR.
- A migration changes the `uses_gen_test.go` files (`go generate ./tools/dbuses`). The stored result of a test of queries is dropped when a table its package registers changes, or the whole schema when it registers that.
- Name the test of a migration `TestMigration<NNNN>...`, `NNNN` being the number of the latest migration file the test applies. The tests of a new migration carry its number.
- When the test runs the SQL, a block or a guide query of another file itself, `NNNN` is the number of that file, not of the latest one applied.
- A test of how the migrations apply, and one that applies every migration (`migrate.Up`, `migrationtest.New`), has a name without a number.
- A migration test that needs the schema before a file starts from `migrationtest.NewFrom` and applies through the file it checks.
- With `migrationtest.NewSeeded`, `through` is the migration before the area when the test applies the rest itself, and the last migration of the area when the test only reads the result.
- A test that counts graph rows deletes every `virtual_entities` row the migrations insert first (the edges go by FK), or counts rows of other types.
- The migrations insert the slot types `cpu` and `mem` and the app config definitions `userConfig`, `domainConfig`, `publicConfigByDomain` and `publicConfig`, and the public allow list item (`app_config_allow_list`) of `publicConfig`.
- A test that adds one of them uses `ON CONFLICT DO NOTHING` or reads the id.

## SQL

- The SQL rules (no `SELECT *`, no `INSERT` without a column list, no `COPY`) and the ban on an alembic migration on main are in the root `AGENTS.md`.
- A first-install database and a database upgraded with alembic differ in column order in some tables.
  - Basis: `go test ./tools/v1db` compares the schema after the migrations, column types, nullability and defaults included, without the column order. The schema files of `tools/v1db` are the two databases before them.
