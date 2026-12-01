<!-- context-for-ai
type: master-bep
scope: v2 Go 코드의 계층, 조립, 의존 규칙, 코드 생성, DB 접근, 테스트 기준
detail-docs: [layers.ko.md, db-api.ko.md, tests-ci.ko.md]
key-constraints: [구현 import 는 assembly 와 app 에서만 허용, 계층 사이 의존 방향은 depguard 가 검사, 인증의 토큰, 쿠키 세션, 권한 판정은 API 전체 단계에서 구현]
phases: 4
-->

# v2 Go 코드 구조

## 목표

v2 Go 코드가 계층, 코드 생성, DB 접근, 테스트 기준을 따라 동작합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 패키지와 계층 구조 | 계층 구조가 없음(`internal/` 은 `doc.go`, `dbtest`, `example` 만) | depguard 가 계층 규칙을 위반하는 import 를 거부 | BAI-1698 |
| 선언에서 코드 생성 | `go:generate` 대상이 없음(`internal/`) | gqlgen, oapi-codegen 생성 코드로 GQL 과 REST 가 동작 | BAI-1703(테스트 틀과 같은 이슈) |
| DB 접근과 설정 | 쿼리 빌더와 설정 조립이 없음(`internal/example`) | 생성형 쿼리 빌더로 store 가 동작하고 Options → Complete → New 로 서버를 조립 | BAI-1701, BAI-1702 |
| 테스트 종류와 기준 | 계층별 helper 와 fake 가 없음(`internal/dbtest`) | 계층별 helper 와 `runtime/fake` 로 테스트가 실행됨 | BAI-1703(API 코드 생성과 같은 이슈) |

## 목표가 아닌 것

- 감사 기록, guard, scope 검색, page, partial bulk, 오류 형식, 로깅: BEP-1086 에서 다룹니다.
- worker 내부(lease, 깨우기, reconciler): BEP-1087 에서 다룹니다.
- 인증의 토큰, 쿠키 세션, 권한 판정은 API 전체 단계(BAI-1012)에서, SSO 와 TOTP 는 worker 붙이기 단계에서 다룹니다.
- migration 파일 형식과 실행기, WebUI 호환 검사, PR gate: BEP-1083 에서 다룹니다.
- 상태 모델과 의도 변경의 history 기록: BEP-1084 에서 다룹니다.
- `tests/integration/` 과 시나리오 실행의 통합: 시나리오 통합(BAI-1157)에서 다룹니다.

## 문서 목록

| 문서 | 내용 |
|---|---|
| [계층과 조립](./BEP-1085/layers.ko.md) | interface 위치, 금지 목록, 설정(Options → Complete → New) |
| [DB 접근과 API 생성](./BEP-1085/db-api.ko.md) | 쿼리 빌더, store 의 트랜잭션 소유, gqlgen 과 oapi-codegen |
| [테스트와 CI](./BEP-1085/tests-ci.ko.md) | 테스트 종류, 계층별 fake 와 helper |

## 설계

### 계층, 조립 패키지와 의존 규칙

![v2 Go 코드의 계층과 조립 패키지](BEP-1085/go-layers.ko.svg)

바이너리마다 조립 패키지 `app` 을, 엔티티마다 `assembly` 를 두고 구현 import 는 두 패키지에서만 허용합니다. 계층 사이 의존 방향은 depguard 가 검사하고 위반 import 는 lint 가 거부하며, `_test.go` 는 테스트에 필요한 구현만 추가로 허용합니다.

| 계층 패키지(`internal/` 아래) | 역할 | 정의하는 interface | 의존할 수 있는 곳 |
|---|---|---|---|
| `domain/<엔티티>` | 엔티티 타입 | 없음 | 없음 |
| `transport` | `rest/<tag>`, `graphql`. 요청 변환과 응답 | Service, 인증 | `domain` |
| `service` | 업무 규칙 | Store | `domain` |
| `store/postgres` | Postgres 구현, service 를 모름 | 없음 | `domain` |
| `reconcile` | worker 의 reconciler | Runtime, Store | `domain` |
| `runtime` | Runtime 구현(`runtime/fake` 포함) | 없음 | `domain` |

| 조립 패키지 | 역할 | 의존할 수 있는 곳 | import 할 수 있는 곳 |
|---|---|---|---|
| `cmd/<binary>` | `main` 만 둠. `app` 을 호출 | `app` | 없음 |
| `internal/manager/app`, `internal/worker/app` | 바이너리 조립, runtime 구현 선택 | 구현, `assembly`, gqlgen 실행 패키지 | `cmd`, `tests/integration` |
| `internal/assembly/<엔티티>` | 엔티티의 구성 요소를 조립 | `domain`, `service`, `transport`, `store/postgres` | `app` |
| `tests/integration` | 조립한 서버로 실행하는 테스트 | `app` | 없음 |

기각한 대안: main 에서 조립. `package main` 은 import 할 수 없어 integration 테스트가 같은 조립을 재사용하지 못합니다.

## 영향

- `v2` 기여자: 계층 규칙을 위반한 import 는 lint 로 거부됩니다.

## 구현 순서

1. depguard 규칙: 계층 규칙을 위반하는 import 를 거부(BAI-1698)
2. 조립 골격: Options → Complete → New 로 서버를 조립(BAI-1701)
3. 쿼리 빌더: store 가 동작(BAI-1702)
4. API 코드 생성과 테스트 틀: GQL 과 REST 가 동작하고 엔티티 하나가 테스트 4종을 통과(BAI-1703)

## 참고

- BEP-1084 v2 전체 아키텍처
- BEP-1083 v2 개발 방식
- Go Code Review Comments, Google Go Style Guide: interface 위치
