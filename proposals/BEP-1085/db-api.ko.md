<!-- context-for-ai
type: detail-doc
parent: BEP-1085 (v2 Go 코드 구조)
scope: api 와 worker 의 DB 쿼리 패키지, store 의 트랜잭션 소유, 강제와 검사, gqlgen 과 oapi-codegen, 스키마 원본
depends-on: [layers.ko.md]
-->

# BEP-1085: DB 접근과 API 생성

## 설계

### 쿼리 방식과 store 패키지

![쿼리 방식과 store 패키지](db-access.ko.svg)

store 가 트랜잭션을 맡고, 쿼리는 api 의 동적 읽기와 정해진 쿼리 두 방식으로 작성합니다. store 패키지는 쓰는 계층 이름으로 나누고 상태 모델과 삭제 수명은 BEP-1084 를 따릅니다.

| 항목 | 규칙 |
|---|---|
| api 의 읽기(동적: filter, 정렬, page, 선택 필드) | 동적 쿼리 틀 `internal/store/postgres/search/` 를 반드시 거침. 틀이 scope 누락과 page 상한 없는 조회를 막음 |
| 정해진 쿼리(api 의 의도 기록, worker 의 claim `FOR UPDATE SKIP LOCKED`, `term` 조건부 전이, batch 삭제) | store 마다 `queries.sql` 의 정적 SQL 에서 sqlc 로 같은 디렉터리의 `internal/sqlgen/` 에 생성. `sqlc.yaml` 에 store 마다 항목 하나 |
| store 메서드 | 연산 하나. `service/operate` 의 shape 함수 하나를 호출하고 타입이 있는 연산, id, 본문을 전달하며 `Gate` 와 감사 기록기를 직접 호출하지 않음 |
| 쓰기 연산 | primary 풀의 트랜잭션에서 `Gate` 가 판정하고 본문을 savepoint 안에서 실행. 성공, 거부, 실패의 감사 기록을 같은 트랜잭션에 쓰고 커밋 후 쓰기 위치(사용자, 권한)를 기록 |
| 읽기 연산 | 연산이 선언한 `ReadTarget`(BEP-1094)과 요청의 쓰기 위치로 풀을 고르고 `REPEATABLE READ READ ONLY` 트랜잭션에서 판정과 읽기를 함. 감사 기록과 쓰기 위치 기록은 없음 |
| 본문의 쓰기 | `internal/store/postgres/ops` 의 spec 으로 선언. 생성은 `EntityWithRolesCreator`, 수정은 `Updater`, purge 요청은 `PurgeRequester`, 삭제는 `Purger`. 조건이 틀린 경우의 오류는 spec 의 `Guard` 가 정함 |
| 이력과 조립 | 삭제 수명의 `state` 와 `desired_state` 가 바뀐 경우만 `transition_history` 에 씀(BEP-1095). `internal/manager/app` 이 연결 풀, `Gate`, 감사 기록기, 그래프 writer, 이력 writer, 쓰기 위치 기록기를 한 번 만들어 `Deps` 로 전달 |

| store 패키지 | 쓰는 계층 | 사용 |
|---|---|---|
| `internal/store/postgres/service/<엔티티>/` | API 서버(디렉터리 이름의 `service` 는 API 서버가 쓰는 store 를 의미하며 계층이 아님) | search 와 sql |
| `internal/store/postgres/reconcile/<엔티티>/` | worker(reconcile) | sql 만 |
| `internal/store/postgres/schema/` | 둘 다 | migration 에서 생성한 table 과 column 상수를 공유. column 상수는 table 과 값의 타입을 가짐 |

기각한 대안: 쿼리 빌더 하나로 모두 작성. api 의 동적 쿼리와 worker 의 최적화 쿼리는 리뷰 기준과 검사가 달라 한 방식으로 강제할 수 없습니다.

### id 와 이름의 타입

DB 코드는 id 와 이름을 엔티티별 타입으로 다룹니다. `sqlc.yaml` 이 id column 과 그것을 참조하는 외래키 column 에 `entity.ID[K]` 를, 이름 column 에 이름 타입(`entity.DomainName`)을 주고 나머지 column 상수(`schema.Col[T]`)는 SQL 타입의 Go 타입을 `any` 없이 받으므로, 다른 타입의 값은 sqlc 함수와 search 조건에서 컴파일되지 않고(`Eq` 는 비교 가능한 타입만 받아 jsonb 와 배열 column 은 컴파일되지 않음) 다른 테이블의 column 은 쿼리를 실행하기 전에 search 가 실패합니다. 이름은 `Parse<Name>` 으로만 문자열에서 만들고, DB 에서 읽은 값은 다시 검사하지 않습니다.

### 강제와 검사

![store 의 의존 강제와 CI 검사](db-enforce.ko.svg)

depguard 가 두 방식의 경계를 강제하고, pull request 의 `sql-check` 잡이 시험 DB 에서 쿼리가 유효한지(sqlc vet) 보고 EXPLAIN 실행 계획의 모든 단계에서 순차 탐색(Seq Scan)을 찾습니다. 리뷰는 정적 SQL 을 파일 하나씩 실행 계획과 함께 보고, api 쿼리는 search 틀을 거쳤는지 봅니다.

| 강제 | 내용 |
|---|---|
| depguard | reconcile store 와 `internal/reconcile` 은 search 와 쿼리 빌더를 import 하지 않음 |
| depguard | service store 와 reconcile store 는 서로 import 하지 않음 |
| depguard | `service`, `reconcile` 은 DB driver 와 SQL 패키지를 직접 import 하지 않음 |
| depguard | api 바이너리 조립은 service store 만, worker 조립은 reconcile store 만 사용 |
| 시험 DB | sqlc vet 이 쿼리 유효성을 보고, 검사 테스트가 실행 계획 전체에서 Seq Scan 을 찾음 |
| 테스트, lint | 타입이 있는 엔티티의 id 나 이름을 참조하는 외래키 column 에 `sqlc.yaml` override 가 없으면 `-short` 테스트가 실패하고, 상수가 아닌 값을 이름 타입으로 직접 변환하면 `go tool lint run` 이 실패 |
| 리뷰 | 정적 SQL 은 실행 계획과 함께, api 쿼리는 search 틀을 거쳤는지 확인 |

| 항목 | 규칙 |
|---|---|
| 쿼리 규칙 | `SELECT *`, column 목록 없는 `INSERT`, `COPY` 를 만들지 않음 |
| 트랜잭션 | store 가 맡음 |
| 연결 | PgBouncer 없이 서버마다 연결 풀 상한을 둠. standby 연결 풀은 선택이고 동작이 읽기 위치를 선언함(BEP-1094) |
| 이름 유일성 | 삭제하지 않은 row 에만 적용 |

### API 코드 생성과 스키마 원본

![API 코드 생성과 스키마 원본](api-generation.ko.svg)

스키마 원본을 먼저 정하고 생성 코드는 `gen/` 패키지에 둡니다. 손으로 쓰는 코드는 생성한 server interface 를 구현하는 handler 와 resolver 입니다. 동작 API 는 `/api` 아래에 두고, GQL 과 REST v2 를 같은 DTO 로 제공하는 계약은 BEP-1084 를 따릅니다.

| 대상 | 규칙 |
|---|---|
| GQL 스키마 원본 | `api/graphql/<엔티티>.graphqls`(각 파일은 `extend type Query`, `extend type Mutation`), `api/graphql/common.graphqls`(scalar, 공통 enum, page) |
| GQL 생성 | `internal/api/graphql/gen/`. gqlgen 의 exec 와 resolver 배치는 follow-schema, 스키마 파일마다 생성 파일 |
| GQL resolver | 손으로 쓰는 `internal/api/graphql/resolver/<엔티티>.resolvers.go`. 루트 resolver 는 엔티티별 resolver 를 조합 |
| REST 스키마 원본 | `api/openapi/<tag>.yaml`, 공통은 `api/openapi/components/*.yaml` |
| REST 생성 | `internal/api/rest/<tag>/gen/`. oapi-codegen 이 tag 마다 생성 |
| REST handler | 손으로 쓰는 `internal/api/rest/<tag>/handler.go`. 생성한 server interface 를 구현 |
| `api/legacy/` | Python 스냅숏과 엔티티별로 나눈 파일. 스냅숏은 수정하지 않고 호환 검사 기준으로 사용. 엔티티의 스키마 PR 이 그 엔티티의 나눈 파일을 지움. 검사는 새 스키마와 남은 나눈 파일을 합친 스키마를 스냅숏과 비교 |

| 생성 파일 | 규칙 |
|---|---|
| 첫 줄 | `// Code generated ... DO NOT EDIT.` |
| PR 화면 | `.gitattributes` 의 linguist-generated 로 접힘 |
| CI | `go generate` 후 diff 없음 검사 |
| 충돌 | rebase 후 다시 생성 |
