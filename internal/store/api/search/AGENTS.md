# store/api/search: Guardrails

`search` builds every global search, scoped search and aggregate.

- A store builds `search.New[T](spec, scanner)` once in its constructor. `Scanner[T].Scan` calls `Row.Scan` once.
- It calls `Global(ctx, db, q)` or `Scoped(ctx, db, scopes, q)` with a `Query`; they are separate methods, one per store method.
- `GlobalStream` and `ScopedStream` are the same frame for an export: they count the rows and iterate them with no page.
- The stream searches call `checktx.Reached` like the others.

## Spec

- One per entity: `NewSpec(SpecOptions{Table, Entity, ID, CreatedAt, ...})`. Build it in the store constructor, not in a package variable.
- A row that is not an entity (a relation row with a composite key, no `created_at`) sets `Key` instead of `ID` and `CreatedAt`; both are excluded and an empty `Key` is no key.
- With `Key` the default order is the key ascending, and the key columns follow the last order key in its direction.
- With `Key`, `Exists` needs a single key column (`errcode.InvalidInput` for a composite key).

| Option | Holds |
|---|---|
| `Settle` | The settle window of the cursor search |
| `Scopes` | A scope type to its column |
| `Joins` (`Join{Local, Remote}`) | The to-one relations an order may reach. `Remote` is a column of the joined table |
| `Exclude` | The condition every search applies (the exclusion of deleted rows) |
| `MaxLimit` | The page limit; zero is `DefaultMaxLimit`, 100 |
| `MaxGroupBy` | The number of group fields of an aggregate |

## FilterSpec

- `FilterSpec[F]` names a column per filter field: `UUIDField`, `StringField`, `NullableStringField` (a column that may be NULL), `TimeField`, `LabelsField` or a hand-written `Field`. `Nested` reads And, Or, Not.
- A store builds it once in its constructor; `Cond(f)` turns a filter into a `Cond`.
- Exception: a declaration with a limit that differs per request (the readable ids of a relation filter) is built per request.

## Cond

- A column is a `schema.Col[T]` and a value is a `T`, passed as a bind argument: `Eq(schema.DomainsID, id)` takes a `DomainID`, not a `UserID` or a `uuid.UUID`.
- The zero `Cond` is no condition and `And` drops it.
- `Eq` of nil (use `IsNull`), `Match` of an empty filter, `Or` or `Not` with an empty condition, and `Exists` inside `Exists` are `errcode.InvalidInput`. `Exists` is one level deep.

| Condition | Column |
|---|---|
| `Eq`, `IsNull` | Any; `Eq` does not compile for a slice type |
| `Match`, `MatchNullable` | A string type (text or varchar) |
| `Int`, `IntNullable` | Integer |
| `Numeric`, `NumericNullable` | Numeric; a value that is not a decimal number is invalid |
| `Time`, `TimeNullable` | Timestamp |
| `ArrayAny`, `ArrayContains` | `[]string` (text[] or varchar[], tags) |
| `NotOrNull`, `And`, `Or`, `Not` | Combine conditions |
| `Exists(join, where)` | `join` is the column of the child table that equals the row id. The label filter and the aggregate use it; a relation filter uses `Relation` |
| `SettingsContains` | Query keys (`domain/entityext/AGENTS.md`, "Query keys") |
| `ReadableSession` | A session id column: the sessions a user holds READ on. A list takes it from `pipeline.ReadNestedSessions` |
| `ReadableEntity` | An id column of the entity type given: the entities of it a user holds READ on. A list takes it from `pipeline.ReadNestedReadable` |
| `OwnedBy` | An id column of the entity type given: the entities of it an owner owns in the permission graph, not through a share |
| `MatchReached(links, where, col, filter)` | A string column of the rows the links reach. A not operator matches a row that reaches no row its positive twin matches |

- Do not use `Match` on an enum column: the list operators and `lower` fail on an enum. Build an enum filter from `Eq` and `NotOrNull`.
- An empty `in` matches no row. An empty `notIn` matches every row for `Match` and `Int`; for `ArrayAny` it matches a row with at least one element.
- `iIn`, `iNotIn` and the other `i` operators scan the table unless the column has a `lower(column)` expression index; `in` uses an index on the column.
- A not operator with a value (`notEquals`, `notIn`, `notContains`, ...) leaves the NULL rows out. Use the `Nullable` form for a nullable column; its not operators match the NULL rows too.
- `notEquals` or `notIn` of a `Nullable` form set with a positive operator (`after` or `before` of `TimeNullable`) matches no NULL row.
- `ArrayAny` applies all its operators to the same element.
- A not operator of `ArrayAny` matches a row with an element that does not match (`notEquals: a` matches `{a, b}`), not a row with no element that matches.
- A GIN index serves `ArrayContains` and `equals` alone or `in` alone of `ArrayAny`.
- The array conditions assume the exec mode in which the server sets the parameter types (pgx default, `CacheStatement`).
- `NotOrNull(col, cond)` is the negation of `cond` on a column that may be NULL; `Not` alone leaves the NULL rows out.

## Relation filter

`query.Relation[F]` (`some`, `every`, `none`, `exists`, BEP-1060) is the filter of a relation of an entity.

- A store registers each relation with `search.NewRelation(cond, links...)`, in its constructor or in the function that turns the filter into a `Cond`. It calls `Relation.Cond(filter)` and copies no `relationCond`.
- `cond` turns the filter `F` of the related rows into a `Cond`. Its conditions name the columns of the last table only.
- A `Link{Child, Parent}` is one step: the rows of the table of `Child` whose `Child` column equals the `Parent` column of the table before it. The first `Parent` is a column of the Spec table.
- A `Parent` of another table than the one before is `ErrForeignColumn`.

| Relation | Links |
|---|---|
| To-many | `Link{Child: <child table>.<fk>, Parent: <table>.id}` |
| To-one | `Link{Child: <target>.id, Parent: <table>.<fk column>}` |
| Two steps (agent, kernels, sessions) | Two links, the second `Parent` a column of the first table |

- A path may pass one table twice or the Spec table again; each link reads its table under its own alias.
- `Link.Where` is a condition on the columns of that link's table.
- `Link.ID` is the id column of the link's table. With it `cond` may use `Labels` and a relation of that table; without it they are invalid.
- `some` and `none` of a to-one relation read the target row.
- `every` is true for a row with no related row, a NULL foreign key included.
- A related row with a NULL in the condition column counts as a match in `every`.
- A mode with no condition and a filter with no mode are `errcode.InvalidInput`.
- `Relation.WithDefault(def)` adds a default condition on the related rows: `def(f)` of the filter of each of `some`, `every` and `none`, and `def` of the zero filter for `exists`, so a mode that names a state does not lift the condition of another. A relation without it has no default.
- The related table needs an index on its `Child` column.

### Rows the parent does not own

- Applies to a scoped search, and to a search decided by the READ of one parent that reads with `searcher.Global` (`SearchUsable`).
- A relation to rows the parent does not own is limited to the ids the acting user may read: the store reads them first and puts them in `Link.Where`, only when the filter has that relation.
- An unreadable related row is seen as absent, so `none`, `every` and `exists: false` can be true for a parent whose only related rows are unreadable.
- A caller that passes `Gate.Unrestricted` and a global (admin) search, which needs the global READ, are not limited.
- A search under groups that has no scope to decide the ids rejects the filter with `errcode.InvalidInput`.

## Labels

- `Labels(entityType, query.EntityLabelRelationFilter)` is the `labels` condition of the search of any entity, on `entity_labels` of the type, joined to the `ID` column of the Spec by `Exists`.
- It has `some`, `every` (true for an entity with no label), `none` and `exists`.
- The `key` and `value` of one condition limit the same label row; two labels are two conditions in an `And`.
- A mode with no condition, a condition with no operator and a filter with no mode are `errcode.InvalidInput`.
- It adds no permission check: a label is read with its entity. It works in `Global` and `Scoped`.
- `LabelFilter` is the condition of one filter on the columns of `entity_labels`, which the list of labels uses.

## Columns and scope

- A column of another table than the one it names is `search.ErrForeignColumn` before the query runs. This covers a condition, an order (a table the Spec does not join), `Query.Columns`, `ID`, `CreatedAt`, `Key`, `Scopes` and `Join.Local` (the last five checked by `NewSpec`).
- An empty scope list and a scope type with neither a `Scopes` column nor a `ScopeLinks` entry are errors; global reads use `Global`.
- `ScopeLinks` maps a scope type to a `ScopeLink{Key, Scope, Where}` of another table: a row is in the scope when a link row has the row id in `Key` and the scope id in `Scope` (the users of a project through the membership rows).
- `Where` limits the link rows and names columns of the link table: exclude a deleted link there. The link table needs an index on `(scope, key)`.
- A type is in `Scopes` or in `ScopeLinks`, and the Spec needs one id or key column.
- `Spec.ScopedStatement` is `Statement` of a scoped search.

## Page

- `Global` and `Scoped` take `Limit` and `Offset`. No argument gives `query.DefaultLimit`; a limit over `MaxLimit` and a negative limit or offset are `errcode.InvalidInput`.
- `Result.Total` counts the rows of the scope and the condition, not the page. An empty page takes one more query.

### Cursor page

- `GlobalCursor` and `ScopedCursor` (BEP-1086 `operations.md`) take a `CursorQuery` and return a `CursorResult` with no total. `Limit` is at least 1.
- The order is fixed to `created_at DESC, id DESC`, so a row inserted during a read changes no later page.
- It needs a Spec with `ID` and `CreatedAt` (else `search.ErrCursorUnsupported`) and an index `(created_at, id)`.
- `Spec.ParseCursor` turns a malformed string into `errcode.InvalidInput`.
- `Next` is the cursor of the last item and nil for an empty page: keep the cursor you sent.
- With a `Settle` window `d` a row with `created_at` after `Now - d` is left out because its commit order is not final; a row exactly `d` old is read.
- Take `d` from the `Options` of the store. A zero `Now` is the time of the call; pass the clock of the caller in a test.

### Partitioned, In, Invalid

- `Partitioned(ctx, searcher, db, Partition{Parents, Column, Query, ParentKey})` reads one page for each parent in one statement and answers a map by parent. `ParentKey` names the parent of a row; a parent absent from the map has an empty page.
- `In(col, ids)` is `col = ANY(...)`; an empty list matches nothing.
- `Invalid(msg)` is a condition that fails the request as `errcode.InvalidInput`.

### Skip

- `Query.Skip` and `CursorQuery.Skip` (`query.Skip`, zero reads everything) omit a part of the answer. A search that skips both parts runs no statement and returns an empty page. The request is still checked.
- Offset search: `Total` drops the count, `Items` counts alone and reads no row (`HasNext` and `HasPrevious` still follow from the count).
- Cursor search: `Items` does not call the `Scanner` and fills `CursorResult.Cursors` without `Items`. `Cursors` alone still fills the cursors and `HasNext`, so it saves nothing.
- A GraphQL resolver sets it from the selection (`api/AGENTS.md`); REST keeps it zero.

## Aggregate

- `Spec.Aggregate(ctx, db, AggregateQuery{Where, Groups, Measures, Order, Limit})` (BEP-1086 `aggregate.md`) answers `query.AggregateResult{Total, Groups}`.
- The total counts the rows `Global` counts for the same `Where`; the `Exclude` condition applies.
- One statement is one snapshot, so the aggregate needs no REPEATABLE READ transaction.
- A store maps its entity's group and order fields to the columns and does not build SQL.
- A NULL value is the one group with a null key; `Group.WithoutNull()` leaves it out of the groups and the total still counts it.
- An unknown zone or interval of `TimeGroup` is `errcode.InvalidInput`.
- With `ToManyGroup` a row is in the group of each distinct child value, counts once in each and once in the total; a row with no child is in the null group.
- `ToManyGroup`s of the same child table and join column share one join, so their values come from the same child row.
- A `ToManyGroup` needs a Spec with one id or key column. A `ToManyGroup` of a `ToManyGroup`, or with a join column of the Spec table, is `errcode.InvalidInput`.
- A group key or a measure value of NULL is nil.
- `DecimalMeasure` sum, min and max are `query.Decimal` text, exact beyond the int64 range.
- `Order` is nil (the keys ascending) or a list of `query.AggregateOrder{By, Index, Direction}`, NULL last, with the keys ascending breaking the tie.
- `ByMin` and `ByMax` fit a time or decimal measure, `BySum` a decimal one. A part that does not fit, an index out of range and an empty list are invalid input.
- `Limit` cuts the groups and not the total: nil is `query.DefaultLimit` and the maximum is `MaxLimit`.
- `MaxGroupBy` caps the group fields (default `DefaultMaxGroupBy`, 2).

## Order

- Map each order field of the entity to a `Ref` (`search.Col(schema.DomainsName)`) in a `search.OrderMap[F]` and turn the request with `search.Resolve`.
- No order gives `created_at DESC`.
- `rank ASC` replaces that default for a store of an entity with a `rank` field a person sets (metric charts, deployment revision presets, runtime variant presets) and for the list of metric presets under a category.
- The frame adds the id as the last key in the direction of the last order key.
- An empty list, an unknown field and a field given twice are `errcode.InvalidInput`.

### Order column

- Index an order column as `(column, id)`.
- A list read under its parent (`entitylabel`, the role users, the idle checker bindings) also gets the index on the order column, because a global search or a large parent sorts all its rows.
- Map a nullable column with `search.NullableCol(column)`: the order is `NULLS LAST` in both directions.
- Index a nullable column as `(column NULLS LAST, id)` and `(column DESC NULLS LAST, id DESC)`.
- A nested order reaches the column of a `Joins` table (LEFT JOIN on a unique remote column, one level).

## Tests

- Use `dbtest.New` with tables created in the test. A check that writes nothing and reads query plans of the migrated tables uses `dbtest.ReadOnly`.
- Call `searchtest.CheckFilterColumns` under `-short` for the `FilterSpec` of an entity store: every field of the filter needs a case, and an unset filter must give no condition.
- In `CheckFilterColumns`, write the case of a column that may be NULL with a not operator (`NotEquals`): with `Equals` alone, `Match` and `MatchNullable` make the same SQL.
- Call `searchtest.CheckOrderIndexes(t, pool, spec, orderMap)` in the test of an entity store: it fails when the first page of an order by any field, in both directions, has a `Seq Scan` with sequential scans turned off.
