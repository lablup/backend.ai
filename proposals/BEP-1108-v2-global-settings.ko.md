# v2 전역 값

## 목표

superadmin 이 설치 전체에 적용되는 값을 API 로 수정하고, 서버를 다시 시작하지 않아도 적용됩니다. 첫 값은 접근 토큰의 최대 만료 일수입니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 전역 값의 조회와 수정 | 일부. table 과 조회 API 가 있고 수정 API 가 없음(`migrations/0155_global_settings.sql`, `api/graphql/global-settings.graphqls`) | superadmin 이 수정하고 로그인한 사용자가 조회 | BAI-3472 |
| 재시작 없는 적용 | 일부. 조회 API 는 요청마다, 접근 토큰 발급은 발급 트랜잭션에서 DB 의 값을 읽고, 수정 API 가 없음(`internal/store/common/globalsettings`) | 수정 후에 시작한 동작이 모든 서버에서 새 값을 사용 | BAI-3472 |
| 접근 토큰의 최대 만료 일수 | 완료. 발급이 저장한 최대를 넘는 만료를 거부(`internal/store/api/ingressaccesstoken/write.go`) | 저장한 최대를 넘는 만료의 발급을 거부 | BAI-3472 |
| 변경 기록 | 아직 없음. 전역 값을 수정하는 동작이 없음(`internal/store/api/`) | 감사 로그에서 누가 어떤 값으로 수정했는지 조회 | BAI-3472 |

## 목표가 아닌 것

- 서버 설정(flag, 환경 변수)의 값: DB 로 옮기지 않습니다.
- 도메인, 프로젝트마다 다른 값: 자원 정책처럼 각 엔티티에서 다룹니다.
- 개인 토큰의 최대 만료 일수: BEP-1093 의 365일을 유지합니다.
- 발급한 토큰의 만료 단축, 일괄 삭제, 전체 토큰 조회: 다루지 않습니다.
- v2 의 배포 토큰에서 옮긴 접근 토큰의 만료 제한: BEP-1092 의 이관에서 다룹니다.
- 요청마다 읽는 값의 캐시와 변경 알림: 그런 값을 추가할 때 정합니다.
- 값의 이전 내용을 보관하는 history: 감사 로그를 사용합니다.

## 설계

### 전역 값의 범위

![전역 값과 다른 값의 위치](BEP-1108/scope.ko.svg)

전역 값은 설치 전체에 하나이고 superadmin 이 운영 중에 수정하며 서버가 DB 에서 읽는 값입니다. 첫 전역 값은 ingress 접근 토큰(BEP-1092)의 최대 만료 일수이고, 다음 값은 column 과 API 필드를 함께 추가합니다. 비밀 값과 일반 사용자에게 숨길 값은 전역 값으로 두지 않습니다.

| 전역 값이 아닌 값 | 두는 곳 | 이유 |
|---|---|---|
| DB, listen, public URL, trusted origin, 암호화 키 | 서버의 flag, 환경 변수(`internal/manager/app/main.go`) | 서버를 시작할 때 필요하거나 비밀 값 |
| 주기, batch, 동시 수, 대기 시간 | `Options` 의 기본값(`internal/worker/app/app.go`, `internal/reconcile/`) | 서버의 부하와 동작을 조정하는 값 |
| 개인 토큰의 최대 만료, 로그인 세션 수명 | `internal/domain/usertoken/format.go`, `internal/domain/login/options.go` | BEP-1093 의 인증 규칙 |
| 보존 기간, client IP 마스킹, entity extension 켜짐 | 각자의 table | 대상마다 row 와 API 가 있음 |
| 자원 제한 | resource policy | 대상마다 다름 |
| 앱 설정 | `app_config_fragments` | 범위별 JSON 이고 서버의 동작이 읽지 않음(`internal/domain/appconfig/`) |

### 저장, 조회, 수정

![전역 값의 조회와 수정](BEP-1108/api.ko.svg)

전역 값은 entity 도 field 도 아니며 BEP-1102 의 `entity_extension` 처럼 권한 타입이 없습니다. 구조 가이드의 묶음과 연결은 바뀌지 않고, 기록과 설정(`record`)에 설정 table 하나가 추가됩니다. 수정하기 전의 값은 감사 로그의 직전 성공 기록으로 확인합니다.

| 항목 | 내용 |
|---|---|
| 저장 | `global_settings` table 의 row 하나. 값마다 `NOT NULL`, 기본값, `CHECK` 가 있는 column. migration 이 row 를 만들고 row 를 생성, 삭제하는 API 는 없음 |
| 첫 column | `max_access_token_lifetime_days` integer, 기본 365, 1 이상 3650 이하. `updated_at` |
| GraphQL | `globalSettings: GlobalSettings!`, `updateGlobalSettings(input: UpdateGlobalSettingsInput!): GlobalSettings!`. 필드 `maxAccessTokenLifetimeDays`, `updatedAt`. 입력에서 뺀 값은 유지 |
| REST | `GET /v2/global-settings`, `PATCH /v2/global-settings` |
| 권한 | 조회는 로그인한 모든 사용자, 수정은 superadmin |
| 거부 | 범위 밖 값은 입력 검증의 400 이고 DB 는 `CHECK` 로 거부. superadmin 이 아닌 수정은 403 |
| 변경 기록 | 감사 로그의 `update_global_settings`. 설명에 입력한 값을 적고 성공, 권한 거부, 실패를 기록. 조회는 기록하지 않음 |

### 값을 읽는 시점

![수정한 값을 읽는 시점](BEP-1108/read.ko.svg)

api 서버와 worker 는 전역 값을 메모리에 보관하지 않고, 값을 사용하는 동작의 트랜잭션에서 읽습니다. 수정이 commit 된 뒤에 읽으면 어느 서버든 새 값이므로 재시작, `NOTIFY`, 주기 재조회가 없습니다. 수정과 동시에 실행 중인 동작은 이전 값을 사용할 수 있습니다.

| 읽는 곳 | 읽는 시점 |
|---|---|
| api 서버의 접근 토큰 발급 | 발급 트랜잭션 |
| 전역 값 조회 API | 요청마다 |
| worker | 값을 사용하는 작업의 트랜잭션. 최대 만료 일수를 사용하는 작업은 없음 |
| WebUI | 값을 사용하는 화면을 열 때 |

### 접근 토큰의 최대 만료 일수

![접근 토큰 발급과 최대 만료 일수](BEP-1108/token.ko.svg)

발급은 서버의 365일 상수 대신 저장한 최대 일수를 사용합니다. 최대를 줄여도 이미 발급한 토큰의 만료는 유지하고, 바로 차단해야 하는 토큰은 purge 합니다. 일반 사용자의 화면은 `globalSettings` 의 `maxAccessTokenLifetimeDays` 를 만료 입력의 상한으로 사용합니다.

| 경우 | 결과 |
|---|---|
| 만료를 지정한 발급 | 지금부터 최대 일수보다 뒤의 시각은 400 |
| 만료를 뺀 발급 | 90일과 최대 일수 중 짧은 기간 |
| 최대를 줄이거나 늘림 | 기존 토큰의 만료는 변하지 않고 이후 발급부터 적용 |
| deployment group 이 발급한 토큰 | 만료가 없고 최대를 적용하지 않음(BEP-1092) |

## 영향

- API: 전역 값의 조회, 수정이 추가되고 토큰 만료의 schema 설명이 바뀝니다.
- 호환: 기본값이 365일이라 값을 수정하기 전의 발급 결과는 같습니다.
- 권한: 권한 타입, 기본 역할, 권한 그래프는 바뀌지 않습니다.
- WebUI: 만료 입력의 상한을 읽고 superadmin 의 설정 화면을 추가합니다.
- 성능: 접근 토큰 발급에 row 하나의 읽기가 추가됩니다.
- BEP-1092: 최대 만료 일수의 전역 값을 이 BEP 가 정합니다.

## 구현 순서

1. 저장과 조회(이슈 미정): `global_settings` 와 조회 API. 로그인한 사용자가 조회
2. 수정(1 이후, 이슈 미정): 수정 API, 검증, 감사 기록. 수정과 변경 기록 목표 해소
3. 접근 토큰 적용(1 이후, 이슈 미정): 발급이 저장한 최대를 사용. 토큰과 재시작 없는 적용 목표 해소
4. WebUI(2, 3 이후, 이슈 미정): 설정 화면과 만료 입력의 상한

## 참고

- [BEP-1092](BEP-1092-v2-app-access.ko.md): 접근 토큰
- [BEP-1093](BEP-1093-v2-credentials.ko.md): 개인 토큰과 인증
- [BEP-1102](BEP-1102-v2-permission-model.ko.md): 권한 타입
- [v2 구조 가이드](../docs/architecture/KNOWLEDGE.ko.md)
