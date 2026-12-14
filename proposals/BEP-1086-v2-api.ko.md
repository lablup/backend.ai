<!-- context-for-ai
type: master-bep
scope: v2 Go API 의 패키지 배치, 기존 REST 와 GQL 호환, 표준 동작, 오류 형식, scope, 이벤트, 인증 틀
detail-docs: [operations.ko.md, bulk.ko.md, scoped-writes.ko.md, aggregate.ko.md, events.ko.md, auth.ko.md]
key-constraints: [Go 는 v2 API 만 제공, 스키마 원본은 api/graphql/ 의 엔티티별 .graphqls 와 api/openapi/ 의 tag 별 yaml(BEP-1085), 스키마 원본은 엔티티마다 새로 씀, api/legacy/ 는 호환 검사 기준 스냅숏, 요청 안에서 외부 호출 없음, 상위 BEP 는 링크하고 다시 쓰지 않음]
phases: 6
-->

# v2 API

## 목표

v2 Go API 가 기존 REST 와 GQL 스키마와 호환되는 표준 동작, 오류 형식, scope, 이벤트, 인증 틀로 동작합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 엔티티별 패키지 배치 | api, store 패키지가 없음(`internal/` 은 `doc.go`, `dbtest`, `example`) | 엔티티 하나가 REST, GQL, store 로 요청에 응답 | BAI-1012 |
| 기존 REST, GQL 호환 | 스키마에서 생성한 Go 코드가 없음(`api/legacy/` 는 스키마 파일만) | WebUI `v2` 브랜치가 생성한 스키마에 대해 relay-compiler 로 컴파일됨 | BAI-1012 |
| 표준 동작과 bulk | 표준 동작 구현이 없음(`internal/` 은 `doc.go`, `dbtest`, `example`) | 엔티티 하나가 8개 표준 동작과 partial bulk 를 제공 | (이슈 미정) |
| 오류 형식과 scope | 오류 코드와 scope 검사가 없음(`internal/` 은 `doc.go`, `dbtest`, `example`) | REST 와 GQL 이 같은 `error_code` 로 응답하고 빈 scope 를 거부 | (이슈 미정) |
| aggregate | v2 GQL 스키마에 aggregate 필드가 없음(`api/legacy/graphql/v2-schema.graphql`) | admin, scoped aggregate 의 total 이 search 의 totalCount 와 같음 | (이슈 미정) |
| 상태 변경 조회 | 상태 필드만 골라 조회하는 경로가 없음(`internal/` 은 `doc.go`, `dbtest`, `example`) | client 가 `nodes(ids)`, bulk get, search 를 polling 해 상태 변경을 받음 | (이슈 미정) |
| 인증 틀과 파일 토큰 | 인증과 토큰 서명이 없음(`cmd/` 는 `doc.go` 만) | 개인 토큰과 쿠키 세션으로 요청하고 api 가 서명한 파일 토큰을 발급 | (이슈 미정) |

## 목표가 아닌 것

- 도메인별 엔티티 필드와 옮기는 순서: 도메인 Epic 에서 다룹니다.
- worker, 전이 함수, 삭제 수명 reconcile: BEP-1087 에서 다룹니다.
- plugin, agent 계약, 앱 접근: BEP-1088, BEP-1089, BEP-1092 에서 다룹니다.
- 보고 수신: BEP-1089 에서 다룹니다.
- Storage Proxy 의 토큰 확인과 업로드 offset: 나중에 추가할 v2 Storage Proxy BEP 에서 다룹니다.
- SSO 와 TOTP 의 구현과 방식별 요청, 응답 형식: worker 붙이기 단계(BAI-1013)에서 이 BEP 의 인증 틀 위에 정합니다.
- GQL subscription 과 SSE: v2 는 두지 않고 client polling 으로 대신합니다.

## 문서 목록

| 문서 | 내용 |
|---|---|
| [표준 동작](./BEP-1086/operations.ko.md) | create, get, search, update, soft delete, restore, purge, 요청한 필드, 중첩 필터 |
| [bulk](./BEP-1086/bulk.ko.md) | partial bulk update, soft delete, restore, purge, bulk get, bulk create, 전체 교체의 요청, gate, 응답 |
| [scope 쓰기와 관계](./BEP-1086/scoped-writes.ko.md) | scope 를 붙인 bulk 쓰기, 관계 연산(link, unlink, enable, disable 과 bulk) |
| [aggregate](./BEP-1086/aggregate.ko.md) | admin, scoped aggregate 의 입력, 응답, 계산 |
| [상태 변경 조회](./BEP-1086/events.ko.md) | 상태 polling 의 주기와 읽기 위치, 기각한 대안 |
| [인증 틀](./BEP-1086/auth.ko.md) | 자격 증명, 권한 판정, 로그인 방식을 붙이는 위치, 파일 토큰 서명 |

## 설계

### 패키지 배치

![엔티티 하나의 패키지 배치와 요청 흐름](BEP-1086/placement.ko.svg)

엔티티 하나는 BEP-1085 의 계층 패키지에 아래 표처럼 놓입니다. REST handler 와 GQL resolver 는 api 가 정의한 동작 interface 의 같은 동작을 호출하고 시그니처에는 domain 타입만 둡니다. Python 에서 REST 와 GQL 이 공유하던 Adapter 는 이 interface 가 대신하고, gate 와 감사 기록은 store 의 모든 동작이 거칩니다.

| 패키지(`internal/` 아래) | 이 BEP 에서 맡는 것 |
|---|---|
| `domain/<엔티티>` | 엔티티 타입, 동작 입력 타입, 순수 규칙. store 에서 읽고 domain 함수로 계산해 store 에서 저장하며, DB 기본값으로 채우던 값은 생성할 때 정해 저장 |
| `api/rest/<tag>` | handler. 생성한 REST 코드와 domain 타입 사이의 변환 |
| `api/graphql/resolver` | 엔티티별 `<엔티티>.resolvers.go`(손으로 작성), 선택한 필드의 전달, DataLoader. `api/graphql/gen/` 은 생성 코드 |
| `store/postgres/service/<엔티티>` | 동작 하나 = 트랜잭션 하나: gate, guard, 쿼리, 요청한 필드의 SELECT, graph 쓰기, 감사 기록, 상태 전이와 history 추가. 커밋 후 worker 에 NOTIFY. 요청 안에서 외부 호출 없음 |
| `service/<엔티티>`(선택) | 동기 외부 호출이 생길 때만 둠. 첫 범위에는 없음 |
| `assembly/<엔티티>` | 위 구성 요소의 조립 |

### 기존 REST, GQL 호환

![스키마 원본에서 생성하는 api 와 호환 검사](BEP-1086/compat.ko.svg)

api 는 `api/graphql/`, `api/openapi/` 의 스키마 원본에서 생성하고, 원본은 엔티티를 옮길 때 이 BEP 의 표준 동작 이름과 모양으로 새로 쓰며 GQL 이름에 `V2` 접미사를 붙이지 않고, aggregate 와 scope 쓰기는 이 BEP 가 스키마에 추가합니다. legacy 스냅숏(`v2-schema.graphql` 의 Query 240, Mutation 414, Subscription 6 필드와 `openapi.json` 의 `/v2` 경로 503개)의 분리, 삭제 규칙과 차이 검사, `relay-compiler` 검사는 BEP-1083 을 따르고, Go 는 `/v2` 밖의 경로 280개를 제공하지 않습니다. Python 과 같거나 다른 지점 다섯 개의 Go 동작은 아래 표대로 정합니다.

| 지점 | Go 의 동작 |
|---|---|
| 빈 scope 목록 | 거부(Python 과 같음). scope 없는 조회는 admin 동작만 |
| 페이지 방식 | offset(`limit`, `offset`)은 모든 엔티티가 제공. cursor 는 필요한 엔티티만 별도 동작(`operations.md` 의 이름 표)으로 제공하고, 제공하는 엔티티는 offset 도 제공 |
| offset 기본값과 totalCount | Python 과 같음. limit 10, totalCount 는 페이지와 같은 SQL 한 문장에서 계산 |
| 페이지 인자를 무시하던 GQL | `vfsStorages`, `objectStorages` 가 인자를 따르고 WebUI Epic 의 작업 항목이 됨 |
| 멤버십 scope 의 원본 | `entity_memberships` 의 그래프 EXISTS. `association_groups_users` 는 읽지 않음 |

| 엔티티를 옮길 때 맞추는 항목 | 규칙 |
|---|---|
| 필드 | `modifiedAt` 은 `updatedAt`, 동작의 시각은 `<동작>At`. 필드는 펼치고, 함께 null 이 되거나 함께 의미를 갖는 값만 object 로 묶음. main 과 BEP 에 근거가 없는 필드는 추가하지 않음. 사용하지 않는 필드는 새 타입에서 빼고 남길 필드는 엔티티 명세에서 하나씩 확인. 새 GQL 항목의 설명은 `Added in 27.01.0`. 같은 이름의 GQL 타입과 REST schema 는 필드, 타입, 필수 여부, enum 값이 같고(GQL camelCase 와 대문자 enum, REST snake_case 와 소문자 enum) `apischema check` 가 검사. 예외는 GQL `fieldId`(와 엔티티의 `entityId`)가 REST `id`(uuid)와 짝이 되고, to-one 참조는 REST 의 id `<x>_id` 이며, `Node` 를 구현한 GQL 타입의 `id`(Relay ID)는 비교하지 않는 것. 공개용 합친 스키마에서는 코드 생성 지시어(`@goTag`, `@goField`)와 생성기 확장 키(`x-oapi-codegen-*`)를 지움 |
| 상태 이름 | 새 API 의 필드는 `desiredState`(조회 전용, 처리할 요청이 없으면 null)와 `state`, enum 은 `<X>DesiredState`, `<X>State`. 기존 API 의 `status` 는 유지하고 값은 변환해 제공 |
| 기존 비활성 row | `is_active = false` 인 domain 은 `state` 가 `deleted`, `desired_state` 가 NULL, `deleted_at` 은 migration 시각. 자동 purge 없음 |
| 커널 id | 다시 실행할 때 새 커널 id 를 만듦(Python 은 같은 row 를 `pending` 으로 되돌림). session 의 커널 목록은 기본으로 현재 커널만 반환 |
| 이름을 참조하는 column | 엔티티 id 로 변경. 변경 전에는 soft delete 한 엔티티의 이름도 다시 사용하지 못함 |
| 기존 history table 5개 | 시작 후 최근 180일을 나눠 복사(BEP-1095) |
| 옮기지 않은 엔티티와의 관계 | 관계 동작은 legacy 파일에 두고 그 엔티티를 옮길 때 변경 |

### 오류 형식

![오류 코드와 REST, GQL 응답](BEP-1086/error-format.ko.svg)

오류는 entity 오류, field 오류, system 오류 세 종류이고 모두 `error_code` 하나를 갖습니다. REST 는 `application/problem+json`(RFC 7807)으로, GQL 은 `errors[].extensions.code` 로 같은 코드를 반환합니다. 4xx 는 사유를 그대로 보이고 5xx 는 title 만 보이며, 오류는 발생한 곳에서 한 번만 로그를 남깁니다.

| 항목 | 규칙 |
|---|---|
| `error_code` | `{domain}_{operation}_{detail}`. 낱말은 하이픈으로 잇고 밑줄은 구분자로만 |
| `domain` | entity 오류는 엔티티 종류, field 오류는 `{소유자}-{field}`, system 오류는 `ErrorDomain` |
| `operation` | create, read, search, update, soft-delete, restore, purge 같은 동작 이름 |
| `detail` | bad-request, not-found, conflict, forbidden, unauthorized 같은 원인 이름 |
| REST 본문 | `type`, `title`, `error_code`, `msg`(선택), `data`(선택). 입력 검증 오류는 `data.errors` 에 `{field, rule, param}` 목록을 담고 `field` 는 JSON 경로(`parts[1].label`) |
| GQL | `extensions.code`. 입력 검증 오류는 `extensions.errors` 에 같은 목록을 담고, 코드는 REST 와 같은 `request_validate_bad-request`. 입력 값은 응답과 로그에 담지 않음 |
| 로그 | 4xx 는 trace, 5xx 는 error. 다시 던지는 계층은 남기지 않음 |

### scope

![접근 형태별 scope 입력](BEP-1086/scope.ko.svg)

non-admin 의 search 는 scope 가 필수이고, scope 는 요청 본문의 엔티티별 입력(`domain`, `project`, `user` 목록, 항목끼리 OR)으로 받습니다. 목록이 비면 거부하고 볼 수 없는 scope 를 하나라도 지명하면 요청 전체를 거부하며, 입력의 scope 종류는 그 엔티티를 소유할 수 있는 scope 로 고정됩니다. 형태별 이름과 gate 는 아래 표를 따릅니다.

| 형태 | 경로 | gate |
|---|---|---|
| admin | `POST /v2/<엔티티>/search`, GQL `admin` 접두사 | superadmin |
| scoped | `POST /v2/<엔티티>/scoped/search`, scope 는 본문 | 지명한 scope 마다 |
| my | `POST /v2/<엔티티>/my/search`, GQL `my` 접두사 | 인증. user scope 는 `current_user()` 로 만듦 |
| public | `POST /v2/<엔티티>/public/<동작>` | 인증한 모든 사용자. 읽기만 |

## 영향

- WebUI: 페이지 인자를 무시하던 GQL 두 곳이 인자를 따르고 WebUI Epic 의 작업 항목이 됩니다.
- SDK, CLI: keypair HMAC 서명 대신 개인 bearer 토큰으로 요청합니다.
- 삭제 요청: purge 는 soft delete 한 엔티티만 받고 기다리지 않고 202 로 답합니다.
- Storage Proxy: 토큰이 Storage Proxy 별 키의 서명(BEP-1093)과 user, 권한 claim 을 갖습니다.
- 운영자: 상태 변경이 MQ 와 Valkey 대신 Postgres 조회(client polling)로 전달됩니다.

## 구현 순서

1. 공통 층과 오류 형식: gate, 감사 기록, guard, 오류 코드, page 가 엔티티 하나에서 동작(이슈 미정)
2. 표준 동작과 bulk: 선언한 스키마가 relay 컴파일을 통과(이슈 미정)
3. scope 쓰기와 관계 연산: scope 쓰기, link, unlink, enable, disable 과 각 bulk 동작(이슈 미정)
4. aggregate: admin, scoped aggregate 가 동작(이슈 미정)
5. 상태 변경 조회: 상태 필드만 골라 조회하는 query 가 polling 으로 동작(이슈 미정)
6. 인증 틀과 파일 토큰: 개인 토큰, 쿠키 세션, 서명 토큰이 동작(이슈 미정)

## 참고

- [BEP-1084 v2 전체 아키텍처](BEP-1084-v2-architecture.ko.md)
- [BEP-1085 v2 Go 코드 구조](BEP-1085-v2-go-code.ko.md)
- [BEP-1083 v2 개발 방식](BEP-1083-v2-development.ko.md)
- [BEP-1060 중첩 필터](BEP-1060-v2-connection-type-nested-filters.ko.md)
- [BEP-1069 삭제 수명](BEP-1069-entity-lifecycle-deletion.ko.md)
- [BEP-1075 관계 연산](BEP-1075-entity-relation-operations.ko.md)
- [BEP-1080 aggregate](BEP-1080-aggregate-ops.ko.md)
- [BEP-1082 요청한 필드 조회](BEP-1082-requested-field-read.ko.md)
- BAI-1012 Epic: v2 API 의 BEP 와 공통 기반
