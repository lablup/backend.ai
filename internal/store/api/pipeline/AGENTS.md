# store/api/pipeline: Guardrails

The steps and the requirement table of each function are in `store/api/AGENTS.md`. This file holds the gate forms a `Writer` or `Reader` adds to its requirement. The role writes of a user that joins a scope or changes its domain are `Roster` (`roster.go`), described in `store/api/AGENTS.md`.

| Need | Form |
|---|---|
| One of several requirements passes (the target READ or the global READ; one of the candidates) | `rbac.AnyOfRequirement{Op, Options}` |
| Other entities the operation refers to need a bit too (the READ of the image, vfolder and network of a session) | `Referencer.References() []rbac.Requirement` on the `Writer` or `Reader` |
| One field of the input needs more (only a superadmin sets it) | `rbac.SuperadminRequirement` in `References()`, returned only when the input sets the field |
| A request names a field row by id alone | `rbac.FieldOwnerRequirement` with `FieldOwnerResolver` on the `Writer` or `Reader` |
| A bulk request names field rows by id alone | `rbac.BulkFieldOwners` with `BulkFieldOwnerResolver[K]` on the `BulkWriter` or `BulkReader` |
| A read of rows before the login | `ReadPublicSearch` with `PublicSearch[T]` |
| A read before the login that is not a search of rows | `ReadPublic` with `PublicReader[T]` |
| The work of the operation is a call to an outside service (the send of a test message) | `Read` with the write permission as its requirement; the call runs after `Read` returns |

- An entity store does not call `Gate` for a reference. It lists the requirement in `References()`, so the rejection is audited and the transaction is the one of the gate.
- `AnyOfRequirement`: the options are tried in order. A rejection moves on to the next option, any other error stops, and when every option rejects the error is the rejection of the first. An option is a Single, Global, Scope, Relation or Superadmin requirement. No option is `InvalidInput`. The entry of a write has the shape and the targets of the option that passed, or of the first when none passes; `Op` is the operation of the entry.
- `References()`: every requirement must pass after the main one, in order; the error of the first that does not is the error of the call, and the entry of a write is a rejection. The entry names the targets of the main requirement only. A field requirement is not a reference. A bulk operation has none.
- `FieldOwnerResolver.FieldOwners(ctx, tx)` runs in the transaction before the gate and returns the owner of each row. A row that does not exist is an `errcode.NotFound` error. `Gate.Bulk` decides the bit on every owner. A rejected owner and a missing row are the same `InvalidInput` for a caller that is not a superadmin; a superadmin gets the `NotFound`. The audit entry of a write records a rejected owner as a rejection and a missing row as a failure. The requirement is fixed before the read: `Requirement()` returns it without the owners. A write names the owners as the targets of its entry. The owner is found by the entity's own function (a column of the row); the `entity_fields` table is not read.
- `SuperadminRequirement` as the requirement of a write adds ` (superadmin only)` to the entry description when the writer has no `AuditDetailer`.
- `BulkFieldOwners`: `FieldOwners(ctx, tx, items)` returns one owner per item in item order, the zero `entity.RuntimeID` for a row that does not exist. `Targets` is not called. A missing row (the zero `entity.RuntimeID`) is not given to the gate: it fails like a rejected item, and its entry names no target. A superadmin runs every body and gets the miss from it.
- `AuditDetailer` and `ItemAuditDetailer[K]` (`AuditItemDetail(item)`) work on `WriteBulk`: the description of the entry of each item ends with ` (<run detail>, <item detail>)`, for a success, a rejection and a failure.
- `PublicSearch{Searcher, Op, Target, Query}` is the form of a public read of rows: the statement is `Searcher.Scoped` with `Public.Scope` as the only scope, so the caller sets `Query.Where`, order and page and cannot reach another scope. An entity store implements `PublicReader` itself only for a read that is not a search of rows.
- `ReadPublic` needs no actor, makes no gate decision and records nothing. Its operation is a READ. It runs in a `REPEATABLE READ READ ONLY` transaction on the pool picked without write positions. A `PublicReader` of its own gets `Public.Scope`, the public singleton, and returns the rows of that scope only: no condition comes from the request. List its route in the `openPaths()` of the slot of the entity, `"<METHOD> /api/..."`: `newHandler` serves it without authentication. Only a route with a method and no path variable (`{`) can be open. The method and the whole path match: `HEAD`, a trailing slash and a percent-encoded path are authenticated.
- `Read` with a write permission records no audit entry and a rejection is not recorded. An operation that has to leave a trace of the call records it in its own write.
