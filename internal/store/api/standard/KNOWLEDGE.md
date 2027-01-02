---
name: store-standard
type: design-rationale
description: "Immediate purge, Filler, BulkRows, audit targets and transition records of the standard operations"
scope: internal/store/api/standard
keywords: [standard, PurgeNow, Immediate, Filler, BulkRows, AuditTargeter, Lifetime]
sources:
  - internal/store/api/standard
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: draft
---

# store standard operations

How `store/api/standard` runs the common operations of an entity. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## standard runs the common operations of an entity

- An entity with no soft delete does not implement `standard.Lifetime`.
- An `Edit` whose update changes other entities too implements `pipeline.AuditTargeter`, and `standard.Update` adds them to the audit entry. Such an `Edit` value is built for one update. The ingress gateway group, which moves the default mark, is one.
- The immediate purge of an entity with no state is `standard.PurgeNow` and `PartialBulkPurgeNow`. Only an entity whose gate is decided by its own id (`Ops().Purge`) uses it; an entity decided by its owner (entitylabel) does not. The entity implements `Immediate` (`Rows` with `Lock` and `PurgeRow`) and sets `standard.Env.Graph` (when it is nil, an Internal error that carries the operation of `Ops().Purge` or `PartialBulkPurge`). `Lock` is a query that reads with `FOR UPDATE`, so the settings stores add one. The delete statement of `PurgeRow` is wrapped with `db.TranslateError(err, type, errcode.Purge)` so a foreign key violation is a Conflict. The row lock, the delete (`row.Purge`) and the graph teardown run in one transaction and the deleted row is returned. An id that does not exist is NotFound for a request the gate passed, and a user without permission gets Forbidden whether or not the id exists. An update or a purge of an entity with an id whose gate is the global gate (`GlobalRequirement`) cannot use `standard.Update` or `standard.PurgeNow`, because both use the `SingleRequirement` of the id. Such a write implements `pipeline.Writer` itself.
- When the `Searchable` of an entity that has child tables implements `Filler` (`Fill(ctx, tx, items)`) too, `GlobalSearch` calls it once with the items of a page that is not empty. `Fill` reads the child rows once, sets them on the items and changes neither their order nor their count. The `Rows.Read` of Get, BulkGet and ReadNested does not call `Fill`, so it fills the children itself. Assert the implementation in a test with a local `var _ standard.Filler[T] = ...` (the lint rule bans a package-level var).
- When `Rows` also implements `BulkRows` (`ReadMany(ctx, tx, ids, op)`), `standard.BulkGet` reads the ids of a request at once. An id it does not return is read with `Read`, so its error is that of a single read. Other `Rows` are read one `Read` for each id.
- standard writes the transition record when `Change` is `Changed`, and sends the wakeup after the commit for a purge request. `Missing` is NotFound.
- The operations of standard are checked in `store/api/standard` on the test table `widgets`, with no entity package (`widget_test.go`); depguard rejects one in the test files of `standard`, `pipeline` and `search`.
- An entity implements `Rows`, `Lifetime`, `Edit` and `Searchable` with one unexported type, and a relation implements `Searchable` for its search. The statements are the entity's; `standard` runs them through `pipeline`.
- `PurgeNow` and `PartialBulkPurgeNow` write no transition record and send no wake-up.
- `standard.Purge` notifies when it changed `desired_state`; a repeated request does not. `PartialBulkPurge` notifies once when a succeeded item changed it. `standard` sends the wake-up, not `pipeline` ([wakeup](../../common/wakeup/AGENTS.md)).
- The `bai` analyzer `standardop` also fails a method that calls another standard operation of the store, a standard operation that comes from a type of another package, an entity store package with no exported `*Store` type, and an exception that is no longer needed.
