---
name: store-migrate
type: constraints
description: "NOTICE logging, the applied time without a zone and the takeover of a database of main"
scope: internal/store/common/migrate
keywords: [migrate, goose_db_version, takeover, lock-wait, NOTICE]
sources:
  - internal/store/common/migrate
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# store migrate

How `store/common/migrate` applies migrations and takes over a database of main. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## Up logs the NOTICEs of a migration

- `common/migrate.Open` opens the database for `Up` and logs the NOTICEs of a migration at info with the text in the field `detail`. The log goes to `slog.Default()`.

## The time a migration applied has no zone

- `public.goose_db_version.tstamp` is a `timestamp` in the time zone of the session that applied the migration. A later migration that compares it with a row time reads it as UTC less 14 hours, the largest offset east of UTC, so no row written after that migration is left out (`0143_drop_deployment_access_tokens.sql`).

## The takeover of a database of main runs before goose

- goose creates its version table outside its session lock (`HasPending`), so `store/common/migrate` takes the same lock and decides before it calls goose. A rejected run creates no goose table.
- The takeover and goose each take the lock. The two waits share `--lock-wait`. The lock is tried every 5 s, so together they can exceed it by 5 s, and by less than 10 s when it is not a multiple of 5 s.

## Up and UpFS apply the migrations

| Package | Does | api | worker |
|---|---|---|---|
| `migrate` | Apply migrations (`Up`, `UpFS` for a set of files, used by the tests and `dbtest`) and their status. `UpResults` is `UpFS` that returns the time of each file, which `tools/v1db` reports. `UpApplied` returns the applied file names and holds a session advisory lock and waits for it up to `lockWait`. `dbtest` and `manager migrate up` call it (`manager migrate up` over the direct connection of `db.Config.DirectConnConfig`, not through a pooler). A test of a migration picks the files by name, not by number. A test that counts graph rows deletes every `virtual_entities` row of the new database first (the edges go by FK) | None | None |

## A migration changes the schema and the rows of main

- A database built by alembic can differ from one built from `0001_initial_schema.sql` in constraints, indexes and column types, and can have the column `endpoints.scaling_group`. `migrations/0012_align_alembic_names.sql` aligns them and drops that column.
- A migration that writes a runtime object with an observed state writes its observed time too (BEP-1087: both are NULL before the first report).
- `entity_labels` has no foreign key to the graph node. A migration that deletes an entity deletes its labels and those of the roles and shares that go with it, before it deletes the node. A migration deletes a label that has no node and reports the count in a `NOTICE`.
- A migration that changes a column drops the partial unique index whose predicate reads it first: the index checks the rows while the UPDATE runs.
- `object_storage` and `vfs_storage` are one entity type, `artifact_storage`. A vfolder is owned by a project and has its location by the id of a storage volume (`migrations/0025_artifact_storages.sql`, `migrations/0028_vfolders.sql`).
- The migration `0074_storage_graph.sql` fills the edges by which the storage group owns and governs an existing storage volume.
- The migration `0077_permission_types.sql` deletes the `permissions` and `role_permission_presets` rows of the pairs that left the permission matrix, and a database it applies to has none of those pairs.
- The migration `0078_scope_admin.sql` deletes the `scope_admin` rows of main that are not UPDATE in a domain or a project (`permissions` and `role_permission_presets`) and adds `scope_admin` UPDATE to the presets `domain_admin` and `project_admin` (scope id NULL) and to the roles made from them.
- The migration `0079_admin_role_deprecation.sql` changes an admin user to `user` and gives it the role of the preset `domain_admin` in its domain, and makes that role from the preset when the domain of a ready admin user has none, and stops when the preset or the graph node of the domain is missing or the role is deleted, which it does not restore (the stop message names the ways to pass: restore the role, set the listed users to `user`, add the graph node, or seed the preset; `migrations/docs/upgrade.md`).
- A container registry row of main is a namespace row of v2 and keeps its id. The server and the credential are new rows with new ids, and their permission graph nodes are made by the migration (`container_registry_split.sql`). The keys of the object storages and the tokens and keys of the Hugging Face and Reservoir registries are `credentials` rows too (`artifact_credentials.sql`). A login or key over the 8192 bytes of the credential settings stops the migration with the name of the registry or storage and without the value. An ecr row with both a password and AWS keys gets a basic and an aws_key credential; a `type` that main does not have stops the migration. An image in PURGING or PURGE_ERROR becomes state purging with desired state purged.
- `0111_migrate_model_values.sql` moves every model deployment that is not migrated (a deployment with no owner that has a revision with a model column) into a model deployment. It writes the model deployment, the model revisions, `managed_by`, the graph node and the targets of the entity shares, which keep their ids. `model_revisions.model_definition_resolved` marks a model definition that main stored in its complete form. It marks the model revisions migrated before that hold that definition too, and it stops on a deployment to migrate that has no graph node.
- `0097_device_information.sql`: a row of `agent_devices` is one device of a node: `(agent_id, device_uuid)` is unique, gone rows included, and a device without a UUID is unique by its location (driver, pool, device name).
- A migration that converts rows checks the rows it cannot convert first and stops with their count and the names of at most 20; a row the spec says to drop is dropped with a `NOTICE` of the count, and its node, labels, shares and the roles scoped to it go with it.

## A migration test seeds the schema before the migration

- A migration test that inserts a role adds the `virtual_entities` row of its scope first: `fk_roles_scope_virtual_entities` is checked at each commit of the test connection.
- A database `dbtest.New` makes has the nodes of the rows of `dbtest/seed/minimum` (the `global` entities, the default `scheduling_profile`, the `resource_slot_type` rows among them). The `row` and `graph` tests delete every `virtual_entities` row first and count only what they write. A store test counts or leaves out the types it names (`store/api/domain/transaction_test.go`). A test of the migrations reads the edges through `graph`.
- The test of the `metric_preset_catalog` migration checks that the templates of the seeds before 0086 (`internal/service/metricpreset/testdata/before_0086`) turn into those of the seeds now, that a template that may not be PromQL, or may not mean the same, is named in a `NOTICE`, and that the permission rows of other entities stay. A selector with no metric name is reported only when none of its matchers leaves out the empty string; syntax the migration does not read is reported. `${{group_by}}` outside a `by` clause (`without`, `on`, `ignoring`, `group_left`) is reported, since its list is left empty. A service test compares, with the same files, the meaning of the query that goes to the metric store.
- A migration test seeds the rows in the shape of the schema before the migration, applies only through the migration it checks (`upThrough`, `openThrough`) and reads the result; a row a migration cannot convert stops it with the rows listed (`internal/store/common/migrate`). A test copies a template database that applied the migrations up to its start point (`migrationtest.NewFrom`). When the tests of an area start from the same seed, they copy a template that applies the migrations of `before`, runs the seed and applies the migrations through `through` (`migrationtest.NewSeeded`; every file of `before` must be in `through` with the same content). `through` is the migration before the area when the test applies the rest itself, and the last migration of the area when the test only reads the result. A test whose subject is the final result of several migrations applies through the last one it needs and names the reason in a comment. A new migration does not change the expected values of the tests of earlier ones. The test of an area ends at its last migration, so the tests that apply every migration to a database with representative rows of the session, storage, policy, user and deployment areas (`TestEveryMigrationAppliesTo...` in `full_apply_test.go`) check that those rows pass every later migration. They do not cover every row shape of an area.
- Every database `dbtest.New` makes has the slot types `cpu` and `mem` (required) and the app config definitions of `dbtest/seed/minimum`. A DB test that adds a slot type of those names uses `ON CONFLICT DO NOTHING` or reads the id, and a test that creates sessions with its own slots clears `required` of the two (`sessiontest.New`, `sessionstoretest.New`). `TestMigration0073AppConfigDefaultsSlotTypesEqualTheSeedFile` keeps the two rows of the migrations equal to `seeds/manager/resource_slot_type`.
- The migration `0093_public_app_config.sql` adds a fourth definition, `publicConfig`, and its `public` allow list item (rank 100), with their graph rows.
