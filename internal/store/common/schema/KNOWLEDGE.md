---
name: store-schema
type: constraints
description: "Column constants and entity id types of the tables, column overrides of sqlc"
scope: internal/store/common/schema
keywords: [schema, tables.go, sqlc.yaml, entity id]
sources:
  - internal/store/common/schema/schema.go
  - tools/internal/migration/hashes.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# store schema

The column constants and the id types of the generated tables. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## Column types come from the migrations and sqlc.yaml

- The column constants of `schema` and the id types of sqlc come from the migrations. The primary key of an entity table is the UUID `id` (except the three policy tables), and a foreign key column that refers to that id has the same entity type (`sqlc.yaml`).
- `schema/table_hashes.txt` holds a hash of the definition of every table, of the whole schema, and the tables each DB function reads, `*` when they cannot be decided (`tools/dbschema`). A statement that is not on one table changes every value, except DML that calls no function, `SET` and a temporary table, which change none. The generation fails on a table, view or function made or changed outside `public` and `pg_temp`, and on a migration whose temporary relation has the name of a lasting one, and when a trigger, a DEFAULT, a CHECK, a generated column or an index calls a function that reads tables, on `SELECT INTO` and on the rename of a function such a definition calls. No package imports it.
- A column that holds an entity id takes the Go type `entity.<Name>ID` in `schema/tables.go`, from the overrides of `sqlc.yaml`. A nullable column takes a pointer to it (`artifact_revisions.import_credential_id`).
- The column overrides of `sqlc.yaml` are in the top-level `overrides.go.overrides`. In the shared settings each entry expands the whole list again and passes the YAML alias limit of sqlc.
- `sqlc.yaml` types the foreign key columns of the storage, vfolder and artifact tables by the entity of the table they refer to; `tools/dbschema` checks it.
