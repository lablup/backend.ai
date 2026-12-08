<!-- context-for-ai
type: master-bep
scope: v2 Go 코드의 계층, 엔티티 패키지, 바이너리와 contract, 조립, 의존 규칙, 코드 생성과 스키마 원본, api 와 worker 의 DB 쿼리 패키지, 테스트 기준
detail-docs: [layers.ko.md, db-api.ko.md, tests-ci.ko.md]
key-constraints: [구현 import 는 assembly 와 app 에서만 허용, 엔티티 패키지끼리 import 하지 않음, 컴포넌트끼리는 contract 만 import, api 의 동적 읽기는 search 틀을 거침, 계층 사이 의존 방향은 depguard 가 검사, 인증의 토큰, 쿠키 세션, 권한 판정은 API 전체 단계에서 구현]
phases: 6
-->

# v2 Go 코드 구조

## 목표

v2 Go 코드가 계층, 코드 생성, DB 접근, 테스트 기준을 따라 동작합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 패키지와 계층 구조 | 계층 구조가 없음(`internal/` 은 `doc.go`, `dbtest`, `example` 만) | depguard 가 계층 규칙을 위반하는 import 를 거부 | BAI-1698 |
| 선언에서 코드 생성 | `go:generate` 대상이 없음(`internal/`) | 스키마 원본(`api/`)에서 gqlgen, oapi-codegen 이 `gen/` 패키지를 생성하고 GQL 과 REST 가 동작 | BAI-1703(테스트 틀과 같은 이슈) |
| DB 접근과 설정 | 동적 쿼리 틀, sqlc 생성 코드, 설정 조립이 없음(`internal/example`) | api 는 동적 쿼리 틀로, worker 는 sqlc 정적 SQL 로 store 가 동작하고 Options → Complete → New 로 서버를 조립 | BAI-1701, BAI-1702 |
| 테스트 종류와 기준 | 계층별 helper 와 fake 가 없음(`internal/dbtest`) | 계층별 helper 와 `runtime/fake` 로 테스트가 실행됨 | BAI-1703(API 코드 생성과 같은 이슈) |
| 엔티티 이관 기준 | 기준이 없음(`internal/store/postgres/service/` 에 domain store 만 있음) | 엔티티 이관 PR 이 설계 절의 이관 기준 표를 따르고 표에 없는 동작은 기반 작업으로 먼저 추가됨 | BAI-1686 |

## 목표가 아닌 것

- 감사 기록, guard, scope 검색, page, partial bulk, 오류 형식, 로깅: BEP-1086 에서 다룹니다.
- worker 내부(lease, 깨우기, reconciler): BEP-1087 에서 다룹니다.
- contract 의 타입 내용: BEP-1089, Storage Proxy 바이너리: v2 Storage Proxy BEP 에서 다룹니다.
- 인증의 토큰, 쿠키 세션, 권한 판정은 API 전체 단계(BAI-1012)에서, SSO 와 TOTP 는 worker 붙이기 단계에서 다룹니다.
- migration 파일 형식과 실행기, WebUI 호환 검사, PR gate: BEP-1083 에서 다룹니다.
- 상태 모델과 의도 변경의 history 기록: BEP-1084 에서 다룹니다.
- `tests/integration/` 과 시나리오 실행의 통합: 시나리오 통합(BAI-1157)에서 다룹니다.

## 문서 목록

| 문서 | 내용 |
|---|---|
| [계층과 조립](./BEP-1085/layers.ko.md) | interface 위치, 금지 목록, 설정(Options → Complete → New), 바이너리와 contract |
| [DB 접근과 API 생성](./BEP-1085/db-api.ko.md) | 쿼리 방식과 store 패키지, 강제와 검사, gqlgen 과 oapi-codegen, 스키마 원본 |
| [테스트와 CI](./BEP-1085/tests-ci.ko.md) | 테스트 종류, 계층별 fake 와 helper |

## 설계

### 계층, 조립 패키지와 의존 규칙

![v2 Go 코드의 계층과 조립 패키지](BEP-1085/go-layers.ko.svg)

바이너리마다 조립 패키지 `app` 을, 엔티티마다 `assembly` 를 두고 구현 import 는 두 패키지에서만 허용합니다. 계층 사이 의존 방향은 depguard 가 검사하고 위반 import 는 lint 가 거부하며, `_test.go` 는 테스트에 필요한 구현만 추가로 허용합니다. 엔티티 패키지끼리는 서로 import 하지 않고, 컴포넌트끼리는 `contract` 만 import 합니다.

| 계층 패키지(`internal/` 아래) | 역할 | 정의하는 interface | 의존할 수 있는 곳 |
|---|---|---|---|
| `domain/<엔티티>` | 엔티티 타입과 순수 규칙(store 에서 읽고, domain 함수로 계산하고, store 에서 씀). DB 기본값으로 채우던 값은 생성할 때 정해 저장 | 없음 | 없음 |
| `api` | `rest/<tag>`, `graphql`. 요청 변환과 응답. 생성 코드는 `gen/` | 동작 interface(store 가 구현), 인증 | `domain` |
| `store/postgres` | 동작 하나를 트랜잭션 하나로 실행(권한 판정, guard, 쓰기, graph, 감사 기록, 의도 기록, NOTIFY). 쓰는 계층 이름으로 나눔 | 없음 | `domain` |
| `service/<엔티티>`(선택) | 동기 외부 호출이 생길 때만 둠. 첫 범위에는 없음 | Store | `domain` |
| `reconcile` | worker 의 reconciler | Runtime, Store | `domain` |
| `runtime` | Runtime 구현(`runtime/fake` 포함) | 없음 | `domain` |
| `contract/<계약>` | 컴포넌트 사이 요청, 보고 타입 | 없음 | `domain` |

| 조립 패키지 | 역할 | 의존할 수 있는 곳 | import 할 수 있는 곳 |
|---|---|---|---|
| `cmd/<바이너리>` | 바이너리마다 하나. `main` 만 둠. `app` 을 호출 | `app` | 없음 |
| `internal/<바이너리>/app` | 바이너리 조립, runtime 구현 선택 | 구현, `assembly`, gqlgen 실행 패키지 | `cmd`, `tests/integration` |
| `internal/assembly/<엔티티>` | 엔티티의 구성 요소를 조립 | `domain`, `api`, `store/postgres` | `app` |
| `tests/integration` | 조립한 서버로 실행하는 테스트 | `app` | 없음 |

기각한 대안: main 에서 조립. `package main` 은 import 할 수 없어 integration 테스트가 같은 조립을 재사용하지 못합니다.

### 엔티티 이관 기준

![엔티티 하나의 이관 순서](BEP-1085/entity-port.ko.svg)

main 의 엔티티 하나를 v2 로 옮기는 PR 은 domain 파일럿(BAI-1703)이 만든 store 구조를 그대로 씁니다. 구조에 없는 동작 모양, 판정, graph 동작이 필요한 엔티티는 그 PR 에서 만들지 않고, 그 기능을 먼저 기반 작업으로 추가한 뒤 이관합니다. 배열과 JSONB 에 든 엔티티 연결과 resource policy 로 옮길 값은 엔티티 이관과 따로 옮깁니다.

| 동작 항목 | 기준 | 맞지 않는 경우 |
|---|---|---|
| ops spec | row 분류(엔티티, field, nested field, dangling field, relation)대로 `ops` spec 을 고름 | main 에 v2 spec 이 없는 table 은 삭제 주체로 분류하고 PR 에 근거를 적음 |
| 동작 모양 | 동작 하나가 `operate` 함수 하나. store 메서드는 `Gate`, 감사를 직접 호출하지 않음 | `operate` 에 없는 모양은 기반 작업으로 먼저 추가 |
| 권한 판정 | `rbacstore.Gate` 의 모양별 판정. main validator 와 같은 결과 | main 과 다른 판정은 기반 작업으로 `Gate` 에 먼저 추가 |
| 감사 기록 | `operate` 가 쓰기마다 기록. `ActionName` 은 main 과 같은 값 | main 에 action 이 없는 동작은 `<action>_<entity>` 규칙으로 정함 |
| 읽기 위치 | 기본 `ReadPrimary`. BEP-1094 가 standby 로 정한 읽기만 `ReadStandby` | BEP-1094 에 없는 읽기는 primary |
| 쓰기 위치 | `operate` 가 커밋 후 기록. 권한 graph 는 `graph.Writer` 함수로만 변경 | 없음 |
| 조회 키 | id 만 받음. 이름은 search 의 name filter 로 찾음 | 없음 |

| 데이터 항목 | 기준 | 맞지 않는 경우 |
|---|---|---|
| 상태 | 되돌릴 수 있는 자원은 `state` 와 purge 요청 `desired_state`, 실행 엔티티는 BEP-1095 의 엔티티별 값 | BEP-1095 표에 없는 엔티티는 BEP-1095 에 값을 먼저 정함 |
| 삭제 | soft delete, restore 는 api 가 `state` 를 변경하고 purge 는 요청만 기록. 정리는 worker | main 에 soft delete 가 없는 엔티티는 purge 요청만 둠 |
| history | 상태 변경만 `transition_history` 에 쓰고 history 검색으로 읽음. 엔티티별 history 읽기는 없음 | 엔티티별 history table 은 BEP-1095 의 복사 대상 |
| 엔티티 연결 | FK column 이나 relation table(`migrations/AGENTS.md`). relation 동작은 link, unlink, enable, disable 이고 두 끝 모두에 권한을 물음 | 배열, JSONB 의 id 와 이름은 이관 전에 relation table 로 옮김 |
| 자원 값 | 엔티티는 자기 성격의 값만 가짐 | 자원 값 column 은 table 에 남기고 resource policy 이관이 옮김 |
| API 스키마 | 엔티티의 스키마 PR 이 `api/legacy/` 의 그 엔티티 파일을 지움 | 없음 |
| PR 단위 | 기반 기능 하나, 엔티티 하나가 PR 하나 | 엔티티 하나가 큰 경우 동작 모양별로 나눔 |

기각한 대안: 엔티티 PR 이 필요한 동작 모양을 함께 추가. 같은 모양이 엔티티마다 다르게 만들어집니다.

## 영향

- `v2` 기여자: 계층 규칙을 위반한 import 는 lint 로 거부됩니다.
- 파일럿에서 확인: 관계 쿼리(중첩 필터, 관계 동작, DataLoader)를 맡는 엔티티 패키지
- 파일럿에서 확인: gqlgen 의 엔티티별 스키마 파일, 루트 resolver 조합, models_gen 충돌
- 파일럿에서 확인: 생성 타입과 domain 변환 코드의 양(autobind 와 변환 생성 도구 비교)
- 파일럿에서 확인: oapi-codegen 의 tag 별 생성과 공통 components 참조
- 파일럿에서 확인: 합친 스키마와 스냅숏의 비교
- 파일럿에서 확인: depguard 규칙의 수와 관리 방식

## 구현 순서

1. depguard 규칙: 계층 규칙을 위반하는 import 를 거부(BAI-1698)
2. 조립 골격: Options → Complete → New 로 서버를 조립(BAI-1701)
3. DB 접근: api 동적 쿼리 틀과 worker sqlc 정적 SQL 로 store 가 동작(BAI-1702)
4. 스키마 분리 도구(BAI-1829): 스냅숏을 한 번 나눠 `api/legacy/` 에 두고 합친 스키마를 검증
5. 파일럿 엔티티: GQL 과 REST 가 동작하고 테스트 4종을 통과하며 영향 절의 "파일럿에서 확인" 여섯 항목을 마침(BAI-1703)
6. 엔티티 이관: 기반 작업을 먼저 추가하고 엔티티마다 PR 하나로 이관 기준 표를 따라 옮김

## 참고

- BEP-1084 v2 전체 아키텍처
- BEP-1083 v2 개발 방식
- Go Code Review Comments, Google Go Style Guide: interface 위치
