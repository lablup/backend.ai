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

입력과 결과는 BEP-1080 을 따르고 이 BEP 는 이름과 gate 만 정합니다. admin 은 superadmin 전용이고 scoped 는 partial bulk 라서 scope 마다 검사해 값 또는 오류를 요청 순서로 반환합니다. 같은 scope 와 filter 에서 `total.count` 는 search 의 `totalCount` 와 같습니다.

| 형태 | 경로와 GQL | 응답 | gate |
|---|---|---|---|
| admin | `POST /v2/<엔티티>/aggregate`, `admin<엔티티>Aggregate` | `{ total, groups }` | superadmin |
| scoped | `POST /v2/<엔티티>/scoped/aggregate`, `scoped<엔티티>Aggregates` | scope 마다 `{ scope, error, total, groups }` | scope 마다 |

| 항목 | 규칙 |
|---|---|
| 입력 | `scope`(scoped 만, 항목마다 종류 하나), `filter`, `groupBy`, `orderBy`, `limit` |
| 스키마 | `v2-schema.graphql` 에 aggregate 필드가 없어 BEP-1080 의 정의로 추가 |

### 계산과 상한

![aggregate 계산과 상한](aggregate-calc.ko.svg)

계산은 BEP-1080 대로 total 과 groups 를 `GROUPING SETS` 쿼리 하나로 구하고, measure 별 쿼리를 REPEATABLE READ 트랜잭션 하나에서 실행합니다. 계산 방식은 `store/postgres/service` 의 measure 에만 있고 service 와 api 에는 나타나지 않습니다. 요청 scope 수, groupBy 필드 수, group 수의 상한은 설정 값입니다.

| 종류 | 값 |
|---|---|
| group type | `EnumGroup`, `DateTimeGroup`, `UUIDGroup`, `StringGroup`, `ToManyGroup` |
| 값 type | `AggregateDateTime`, `AggregateDecimal`, `AggregateBoolean` |
| 선택하지 않은 key | `groupBy` 에 없는 key 필드는 GQL 에서 null, REST 응답에서 제외 |
| 값이 NULL 인 key | 모든 계층에서 null |
