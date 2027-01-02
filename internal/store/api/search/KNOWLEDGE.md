---
name: store-search
type: constraints
description: "Order fields on nullable columns, order indexes, filter column declaration and its check"
scope: internal/store/api/search
keywords: [search, NullableCol, FilterSpec, CheckOrderIndexes, CheckFilterColumns]
sources:
  - internal/store/api/search
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: draft
---

# store search

What `store/api/search` asks of an entity store that declares its order and filter fields. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## Order and filter fields are declared and tested

- An order field on a nullable column maps it with `search.NullableCol`; with `search.Col` a descending order puts the NULL rows first.
- A store test checks the index of each order field with `searchtest.CheckOrderIndexes` and leaves no field out. A new order field comes with its index in a migration.
- A store declares the column of each filter field in a `search.FilterSpec` built in its constructor, which turns the filter with its And, Or and Not into a `Cond`; `searchtest.CheckFilterColumns` checks the declaration without a database (`storagegroupstore`). A declaration with a limit that differs per request (the readable ids of a relation filter) is built per request (`agentstore`).
- The check tells a column that may be NULL from one that may not only when the case uses a not operator (`NotEquals`): with `Equals`, `Match` and `MatchNullable` make the same SQL.
- The store test of an entity calls `searchtest.CheckOrderIndexes` with `SpecOf` of `export_test.go`, so each order field has an index. The check only reads query plans, so it runs on the shared read-only database (`dbtest.ReadOnly`) too, as the domain store test does.
