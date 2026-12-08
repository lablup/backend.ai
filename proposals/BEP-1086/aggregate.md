<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: Names, gate, response and calculation limits of admin and scoped aggregate
depends-on: [operations.md, bulk.md]
-->

# BEP-1086: aggregate

## Design

### Names and response

![aggregate request and response](aggregate-request.svg)

Input and result follow BEP-1080, and this BEP decides only names and gates. admin is superadmin only, and scoped is partial bulk, so it checks per scope and returns a value or an error in request order. For the same scope and filter, `total.count` equals the `totalCount` of search.

| Form | Path and GQL | Response | gate |
|---|---|---|---|
| admin | `POST /v2/<entity>/aggregate`, `admin<entity>Aggregate` | `{ total, groups }` | superadmin |
| scoped | `POST /v2/<entity>/scoped/aggregate`, `scoped<entity>Aggregates` | `{ scope, error, total, groups }` per scope | Per scope |

| Item | Rule |
|---|---|
| Input | `scope` (scoped only, one kind per item), `filter`, `groupBy`, `orderBy`, `limit` |
| Schema | `v2-schema.graphql` has no aggregate field, so it is added with the definition of BEP-1080 |

### Calculation and limits

![aggregate calculation and limits](aggregate-calc.svg)

As in BEP-1080, total and groups come from one `GROUPING SETS` query, and the per-measure queries run in one REPEATABLE READ transaction. The calculation method lives only in the measure of `store/postgres/service` and does not appear in service or api. The limits on the scope count, the groupBy field count and the group count are config values.

| Kind | Value |
|---|---|
| group type | `EnumGroup`, `DateTimeGroup`, `UUIDGroup`, `StringGroup`, `ToManyGroup` |
| value type | `AggregateDateTime`, `AggregateDecimal`, `AggregateBoolean` |
| Unselected key | A key field outside `groupBy` is null in GQL and left out of the REST response |
| Key whose value is NULL | null in every layer |
