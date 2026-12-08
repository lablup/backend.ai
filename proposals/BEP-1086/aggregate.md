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

Input and result follow BEP-1080, and this BEP decides only names and gates. admin has the same gate as admin search, and scoped is partial bulk, so it checks per scope and returns a value or an error in request order. For the same scope and filter, `total.count` equals the `totalCount` of search, and the default `ready` state condition is the same too.

| Form | Path and GQL | Response | gate |
|---|---|---|---|
| admin | `POST /v2/<entity>/aggregate`, `admin<entity>Aggregate` | `{ total, groups }` | READ on `global`. superadmin and monitor pass |
| scoped | `POST /v2/<entity>/scoped/aggregate`, `scoped<entity>Aggregates` | `{ scope, error, total, groups }` per scope | Per scope |

| Item | Rule |
|---|---|
| Input | `scope` (scoped only, one kind per item), `filter`, `groupBy`, `orderBy`, `limit` |
| Schema | `v2-schema.graphql` has no aggregate field, so it is added with the definition of BEP-1080 |

### Calculation and limits

![aggregate calculation and limits](aggregate-calc.svg)

As in BEP-1080, total and groups come from one `GROUPING SETS` statement, so no REPEATABLE READ transaction is needed. The calculation method lives only in `store/postgres/search` and does not appear in service or api. The limits on the scope count, the groupBy field count and the group count are config values.

| Kind | Value |
|---|---|
| group type | `EnumGroup`, `DateTimeGroup`, `UUIDGroup`, `StringGroup`, `ToManyGroup` |
| value type | `AggregateDateTime`, `AggregateDecimal`, `AggregateBoolean` |
| Key field outside `groupBy` | Left out of the REST response, null in GQL |
| Value fields | Always computed in the same query statement, selected or not |
| `EnumGroup.includeEmpty` | A reserved field. `true` is 400 |
| Key of a time bucket | The UTC instant at which the bucket starts in the requested time zone. A week starts on Monday |
| Key whose value is NULL | null in every layer |
