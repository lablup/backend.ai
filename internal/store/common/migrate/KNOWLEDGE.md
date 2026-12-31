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
