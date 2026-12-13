# store: Guardrails

The layout and the design background are in `KNOWLEDGE.md`. This document lists only the rules to keep and the tool that checks each one.

## Layout

| Rule | Check |
|---|---|
| `store/api` and `store/worker` do not import each other | depguard |
| `store/common` does not import `store/api` or `store/worker` | depguard |
| Entity code lives only in `store/api/<entity>` and `store/worker/<entity>`. `common`, `standard`, `pipeline` and `search` do not import `domain/<entity>` | depguard |
| `store/api/<entity>` packages do not import each other, nor do `store/worker/<entity>` packages | `siblingimport` |
| Inside `store/common` only `row` imports `graph`. The other common packages import only `db` and `schema` | depguard |

## API server store

| Rule | Check |
|---|---|
| Only `pipeline` opens a transaction. `store/api/<entity>` and `standard` do not call `db.InTx` or `db.InReadTx` | forbidigo |
| A public method of a BEP-1086 standard operation is one line that calls a function of `standard`. Only a non-standard operation calls `pipeline` directly | review |
| Public methods are provided in `domain/capability` bundles. An operation that names its target by id has its single and Partial forms together | the bundle embedding of `api/<entity>api` and the assignment in `manager/app` (compile) |
| A scoped operation runs with a `query.ScopedInput` input and a `ScopeTarget`, and the scopes of its search condition come only from `Granted.Scopes` | the signature of `search.Scoped`, which takes `Granted` (compile) |
| `standard` writes the transition record and the wakeup from `Updated[T].Change`. An entity store does not call `history.Writer` or `wakeup` | depguard |
| A read writes no audit row and no write position | the read step list of `pipeline`, tests |

## Worker store

| Rule | Check |
|---|---|
| It reads and writes with its own sqlc queries. It calls `common/row` for a create or a purge and `common/history` for a transition record | review, tests |
| It writes the conditional update or delete and the transition record in one transaction | tests |
| A repeated failure raises `attempts` instead of adding a row, and the retry count is read from it | tests |

## common

| Rule | Check |
|---|---|
| `row`, `graph`, `history` and `wakeup` run in the transaction of the caller and do not open one | forbidigo |
| The actor of a transition record is an input. It is not taken from the context | tests |

## All packages

- A read transaction is `REPEATABLE READ READ ONLY`; a write transaction is `READ COMMITTED` with row locks. The tx step of `pipeline` sets them, and no other code sets an isolation level.
- A store package uses no function-typed field, function argument or function literal. The only exception is an argument of a function outside this module (`pgx.BeginFunc`, `pgx.CollectRows`).
