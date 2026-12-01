<!-- context-for-ai
type: detail-doc
parent: BEP-1085 (v2 Go 코드 구조)
scope: 쿼리 빌더, store 의 트랜잭션 소유, gqlgen 과 oapi-codegen
depends-on: [layers.ko.md]
-->

# BEP-1085: DB 접근과 API 생성

## 설계

### DB 접근과 store

![DB 접근과 store](db-access.ko.svg)

store 가 트랜잭션을 맡고 쿼리는 생성형 쿼리 빌더로 작성합니다. 상태 모델과 삭제 수명은 BEP-1084 를 따릅니다.

| 항목 | 규칙 |
|---|---|
| 쿼리 | table 타입을 생성하는 쿼리 빌더 하나로 고정 쿼리와 동적 검색을 작성 |
| 쿼리 규칙 | `SELECT *`, column 목록 없는 `INSERT`, `COPY` 를 만들지 않음 |
| 트랜잭션 | store 가 맡음 |
| 연결 | PgBouncer 없이 서버마다 연결 풀 상한을 둠 |
| 이름 유일성 | 삭제하지 않은 row 에만 적용 |

기각한 대안: sqlc 와 문자열 빌더. 고정 쿼리는 sqlc 로, 동적 검색은 문자열 빌더로 나뉘어 쿼리 작성 방식이 둘이 됩니다.

### API 코드 생성

![API 코드 생성](api-generation.ko.svg)

스키마를 먼저 정하고 코드를 생성합니다. 동작 API 는 `/api` 아래에 두고, GQL 과 REST v2 를 같은 DTO 로 제공하는 계약은 BEP-1084 를 따릅니다.

| 대상 | 규칙 |
|---|---|
| GQL | `api/legacy/` 의 v2 GQL 스키마에서 gqlgen 으로 생성 |
| GQL 실행 패키지 | 패키지 하나이므로 `app` 만 import. resolver 는 얇게 두고 `assembly` 가 resolver 조각을 만듦 |
| REST | `api/legacy/` 의 `openapi.json` 에서 oapi-codegen 으로 생성. tag 별 패키지 |
| REST handler | tag 별 패키지(`transport/rest/<tag>`)마다 하나 |
