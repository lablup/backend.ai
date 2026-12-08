<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: admin, scoped aggregate 의 이름, gate, 응답, 계산 상한
depends-on: [operations.ko.md, bulk.ko.md]
-->

# BEP-1086: aggregate

## 설계

### 이름과 응답

![aggregate 요청과 응답](aggregate-request.ko.svg)

입력과 결과는 BEP-1080 을 따르고 이 BEP 는 이름과 gate 만 정합니다. admin 은 admin search 와 같은 gate 이고 scoped 는 partial bulk 라서 scope 마다 검사해 값 또는 오류를 요청 순서로 반환합니다. 같은 scope 와 filter 에서 `total.count` 는 search 의 `totalCount` 와 같고, 기본인 `ready` 상태 조건도 같습니다.

| 형태 | 경로와 GQL | 응답 | gate |
|---|---|---|---|
| admin | `POST /v2/<엔티티>/aggregate`, `admin<엔티티>Aggregate` | `{ total, groups }` | `global` 의 READ. superadmin 과 monitor 통과 |
| scoped | `POST /v2/<엔티티>/scoped/aggregate`, `scoped<엔티티>Aggregates` | scope 마다 `{ scope, error, total, groups }` | scope 마다 |

| 항목 | 규칙 |
|---|---|
| 입력 | `scope`(scoped 만, 항목마다 종류 하나), `filter`, `groupBy`, `orderBy`, `limit` |
| 스키마 | `v2-schema.graphql` 에 aggregate 필드가 없어 BEP-1080 의 정의로 추가 |

### 계산과 상한

![aggregate 계산과 상한](aggregate-calc.ko.svg)

계산은 BEP-1080 대로 total 과 groups 를 `GROUPING SETS` 쿼리 한 문장으로 구하므로 REPEATABLE READ 트랜잭션이 필요하지 않습니다. 계산 방식은 `store/postgres/search` 에만 있고 service 와 api 에는 나타나지 않습니다. 요청 scope 수, groupBy 필드 수, group 수의 상한은 설정 값입니다.

| 종류 | 값 |
|---|---|
| group type | `EnumGroup`, `DateTimeGroup`, `UUIDGroup`, `StringGroup`, `ToManyGroup` |
| 값 type | `AggregateDateTime`, `AggregateDecimal`, `AggregateBoolean` |
| `groupBy` 에 없는 key 필드 | REST 응답에서 제외, GQL 은 null |
| 값 필드 | 선택 여부와 상관없이 같은 쿼리 문장에서 항상 계산 |
| `EnumGroup.includeEmpty` | 예약된 필드. `true` 는 400 |
| 시간 bucket 의 key | 요청한 time zone 에서 bucket 이 시작하는 시각의 UTC 시점. week 는 월요일에 시작 |
| 값이 NULL 인 key | 모든 계층에서 null |
