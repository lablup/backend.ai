# v2 코드 구조

## 목표

v2 Go 코드를 조립, 진입, 동작, 구현, 공용의 다섯 층과 포트로 나누고, 패키지 사이의 import 방향을 구조도 데이터로 검사합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 층과 포트 | 아직 없음. 다섯 층의 정의가 없음(`internal/AGENTS.md`) | `internal/` 의 모든 패키지가 구조도의 상자 하나에 속함 | BAI-3116 |
| 외부 호출 패키지 | 아직 없음. 외부 시스템별 client 패키지가 없음(`internal/`) | 외부 요청 코드가 `clients/<시스템>` 에 있음. auth 의 IdP HTTP 는 제외 | (이슈 미정) |
| 종류별 구현 선택 | 아직 없음. 구현을 고르는 패키지의 공통 위치가 없음(`internal/`) | `providers/<능력>/<구현>` 을 추가하고 조립에서 등록해 종류를 추가 | (이슈 미정) |
| 구조 검사 | 아직 없음(`tools/lint/rules/`) | 구조도에 없는 import 가 `go tool lint run` 에서 실패 | BAI-3116 |
| alembic DB 의 goose 전환 | 이어받기만 있음. 두 DB 의 결과 schema 비교가 없음(`internal/store/common/migrate/`) | 26.10 최신 DB 와 빈 DB 의 `migrate up` 결과 schema 가 같음 | BAI-3343 |

## 목표가 아닌 것

- migration 시간 측정과 스테이징 DB 검증: 별도 Epic 에서 다룹니다.
- 큰 테이블을 한 번만 재작성하는 migration: 시간 측정 후 정합니다.
- 예전 history 의 이관: BEP-1095 에서 다룹니다.
- 자원 수량 검사 같은 엔티티 공통 부품: 이 BEP 밖의 작업입니다.
- client 호출 결과의 DB 캐싱: 다루지 않습니다.
- Storage Proxy 의 층: BEP-1100 을 따르고 변경하지 않습니다.

## 설계

### 계층과 포트

![API 서버의 층](BEP-1107/api-server.ko.svg)

![worker 의 층](BEP-1107/worker.ko.svg)

| 층과 하는 일 | API 서버 | worker | import 할 수 있는 곳 |
|---|---|---|---|
| 조립: 구현을 만들어 포트에 넣고 서버를 시작, 종료(listener, `http.Server`, 진입 층의 handler 연결) | `apiserver/app`(지금 `manager/app`), `manager/roleseed`. 실행 파일 `cmd/manager-api`(지금 `cmd/manager`) | `worker/app`. 실행 파일 `cmd/manager-worker`(지금 `cmd/worker`) | 모든 층. store 는 자기 서버의 것과 `store/common` |
| 진입: 요청, lease, wake-up 을 받아 동작을 호출 | `api/middleware`, `api/rest/<tag>`(`gen` 포함), `api/graphql`(`resolver`, `gen` 포함) | `reconcile.Worker` | 진입, 동작, 공용. `reconcile` 은 공용 |
| 동작: 동작 하나를 정하고 포트를 정의 | `api/<entity>api` | `worker/machines/<entity>`: wake-up 을 받은 엔티티 하나의 다음 Step. `worker/periodic/<이름>`: 주기마다 lease 를 가진 worker 하나가 실행하고 엔티티별 상태가 없으며 `RegisterPeriodic`(지금 `RegisterRoutine`)으로 등록 | 공용. Machine 과 periodic 은 `reconcile` 의 계약도 |
| 구현: 포트를 구현 | `store/api`, `store/common`, `clients`, `providers/<능력>/<구현>` | `store/worker`, `store/common`, `clients`, `providers/<능력>/<구현>` | `store`: 공용, `store/common`, 자기 서버의 공유 store(API 서버는 `pipeline`, `search`, `standard`, `rbac`, `audit`, `writepos`, worker 는 `lease`, `listen`, `history`). `clients`: `domain`, `routine`, 호출 라이브러리. `providers`: 공용, 같은 능력의 패키지, `clients`(값은 조립이 넣음). `providers/runtime` 은 `reconcile`(Clock, LeasedSet)도. `clients`, `providers` 는 store 를 import 하지 않음 |
| 공용: 여러 층이 사용하는 타입, 계약, 도구 | `domain`, `specbuilder`, `routine`, `providers/<능력>` 의 계약(`providers/auth/classify` 포함), `api/rest/problem`, `api/restfilter`, `api/validate`, `api/graphql/scalar`, `api/pageinput`, `api/httpctx`, `api/compat` | `domain`, `specbuilder`, `routine`, `providers/<능력>` 의 계약 | `domain`: `domain`. `routine`: 없음. `specbuilder`: `domain`, 형식 라이브러리. 계약: `domain`, `routine`, 같은 능력의 계약. `api` 도구: `domain`, `api` 도구 |
| 테스트 도구: 테스트가 사용하는 helper | `dbtest`, `api/frametest`, `*plugintest`, `*apitest`, `*storetest` 처럼 이름이 `test` 로 끝나는 패키지, `example` | 같음 | 제한 없음. 테스트 파일이 이 패키지를 import |
| Storage Proxy: 층은 BEP-1100 | `storageproxy/**`, `api/storageproxy/**`(별도 바이너리) | 해당 없음 | 자기 패키지, 공용, `api/middleware` |

| 항목 | 규칙 |
|---|---|
| 포트 | 동작 층이 store, client 포트를 정의하고 provider 는 `providers/<능력>` 의 계약을 사용. 구현 층이 구현하고 조립이 넣음 |
| 포트를 두지 않는 곳 | `domain` 은 `clients`, `providers` 가 구현하는 포트를 정의하지 않음(`registryclient` 는 `providers/containerregistry` 의 계약). store 는 외부를 호출하지 않고 외부 포트를 정의하지 않음. `metricchart.QueryChecker`, `authprovider.Addresser` 의 호출과 `metricpreset.QueryChecker` 는 `<entity>api` 로, `store/worker/deployment` 의 `Metrics` 는 deployment Machine 의 포트로 이동 |
| 테스트 파일 | 모든 층의 규칙을 테스트 파일에도 적용하고 테스트 도구 패키지는 예외. 층 사이나 client 와 Storage Proxy 를 잇는 테스트는 조립 패키지에 두고, 그 테스트 파일은 다른 서버의 store 와 `storageproxy/**` 도 import 할 수 있음 |
| 공유 store | 엔티티 domain 을 import 하지 않음. `store/api/audit` 이 마스킹 인터페이스를 정의하고 조립이 구현을 넣으며, 정책은 기록과 같은 트랜잭션에서 읽음 |
| 조립의 제한 | `apiserver/app` 은 `clients/kubernetes`, `providers/runtime` 을 import 하지 않음 |
| 합성과 권한 | service 레이어는 없음. store 판단의 트랜잭션이 끝난 후 외부를 호출하는 합성과 login 흐름은 `<entity>api` 의 decorator. 권한은 store 가 판단하고 decorator 는 다른 엔티티의 Ops 를 import 하지 않음 |
| 데이터 build | `specbuilder` 는 입력을 domain 값으로 만들고 DB 와 외부를 직접 호출하지 않음. `specbuilder/modeldefinition` 은 파싱과 파일 읽기를 맡고 파일은 자기 `Files` 포트로 읽음 |

manager 는 서버가 아니라 제품의 이름으로 사용합니다. 구조 가이드의 엔티티 묶음과 연결은 변경되지 않습니다. 가이드의 "코드 계층과 import" row 는 이 BEP 와 구조도를 참조하게 됩니다.

### 외부 호출과 구현 선택

| client(새 패키지) | 하는 일 | 사용하는 서버 | 지금 코드 |
|---|---|---|---|
| `clients/kubernetes` | kube API 로 kernel, network 실행과 감시, HTTPRoute 기록 | worker | `runtime/kubernetes` |
| `clients/storageproxy` | 파일 토큰 서명: API 서버가 Storage Proxy 별 키로 서명해 사용자의 client(SDK, CLI, 브라우저)에 주고 그 client 가 요청(형식과 키는 BEP-1093, BEP-1100 그대로). 파일 하나 읽기: API 서버가 그 경로만 허용하는 짧은 파일 토큰을 `Authorization` 헤더에 넣어 사용자용 listener 의 `GET /v1/files/content` 로 받음. vfolder 동작, 사용량, 파일 읽기: worker 가 BEP-1100 의 인증으로 요청 | API 서버, worker | `worker/storageproxyclient`, `service/vfolder` |
| `clients/containerregistry` | HTTP, SigV4 서명 | API 서버, worker | `service/containerregistry` |
| `clients/prometheus` | Prometheus HTTP | API 서버, worker | `datasourceplugin/prometheus` |
| `clients/ldap` | LDAP 요청 | API 서버, worker | `service/ldapclient` |
| `clients/webhook` | webhook HTTP | API 서버, worker | `service/notification` |
| `clients/email` | SMTP 전송 | API 서버, worker | `service/notification` |

| provider(새 패키지): 구현 | 종류를 고르는 row | 사용하는 서버 | 지금 코드 |
|---|---|---|---|
| `providers/metric`: `prometheus`(PromQL 조합과 범위 조건 포함) | `data_sources.kind`(`signal` 이 `metric`) | API 서버, worker | `datasourceplugin`, `service/metricquery`, `metricpreset`, `metricchart` |
| `providers/log`: `victorialogs`(BEP-1103) | `data_sources.kind`(`signal` 이 `log`) | API 서버, worker | 아직 없음 |
| `providers/runtime`: `registry`, `kubernetes`, `fake` | `execution_environments.kind` | worker | `worker/environment`, `worker/kubernetesenv`, `runtime/fake` |
| `providers/notification`: `webhook`, `email` | `notification_channels.type` | API 서버, worker | `service/notification` |
| `providers/containerregistry`: `v2`, `harbor`, `ecr` | `container_registries.type` | API 서버, worker | `service/containerregistry` |
| `providers/auth`: `oidc`, `oauth2`, `ldap`, `password`, `webhook`(공통 코드 `oauthkit`) | `auth_providers.kind` | API 서버, worker | `authplugin` |

`clients/<시스템>` 은 요청을 보내고 응답을 받는 일만 하며 `domain`, `routine`, 호출 라이브러리를 import 하고, `providers` 는 row 의 종류로 구현을 골라 결과를 domain 값으로 변환하며 계약은 능력 디렉터리에 두고 구현은 조립이 등록합니다. `providers/runtime/registry` 는 `kubernetes`, `fake` 를 import 하지 않고 조립이 만든 Factory 를 받으며, `clients/kubernetes` 와 `providers/runtime` 은 worker 전용이라 API 서버의 패키지는 import 하지 않습니다. auth 의 IdP HTTP 는 BEP-1101 의 `Env` 로 호출하고 `clients` 로 이동하지 않습니다.

### alembic DB 의 goose 전환

| DB 상태 | `migrate up` |
|---|---|
| goose 기록이 없고 `alembic_version` 이 26.10 최신 head | `0001` 을 적용 완료로 표시하고 `0002` 부터 실행 |
| goose 기록이 없고 `alembic_version` 이 다른 값 | 26.10 최신까지 alembic 으로 올리라는 안내와 함께 멈춤 |
| 빈 DB | `0001` 부터 실행 |

goose 전환은 26.10 최신까지 alembic 으로 올린 후의 중단 배포이며, CI 는 26.10 DB 와 빈 DB 의 결과 schema 를 비교합니다.

### 구조 검사

| 구조도 데이터(`docs/architecture/code/`, 새 경로) | 의미 |
|---|---|
| 그림 | 1 depth(API 서버, worker, Storage Proxy)와 2 depth(계층마다). `tools/figure` 가 SVG 로 그림 |
| 상자 | 패키지 경로. 와일드카드 사용 |
| 선 | 실선은 허용하는 import, 점선은 포트 호출(import 아님). 검사는 실선을 읽음 |
| `planned` 상자 | 목표에 있고 아직 패키지가 없음 |
| `deprecated` 상자 | 없어질 패키지. 그 상자로 가는 지금의 import 는 선으로 남기고 새 선은 추가하지 않음 |
| `tools/lint` 분석기 | 모든 패키지가 상자 하나에 속하는지와, 실제 import 가 같은 상자 안이거나 선을 따르는지 확인. 엔티티 패키지끼리의 import 는 `siblingimport` 가 검사 |

| 규칙 | 작성하는 위치 |
|---|---|
| 층 사이 import 방향 | 구조도 데이터 |
| 외부 라이브러리 import 제한 | `.golangci.yml` |
| 이행 중 아직 데이터로 이동하지 않은 방향 | `.golangci.yml` 의 depguard |
| pipeline 밖 DB 접근 | lint. API 서버의 store 는 pool 대신 pipeline 의 실행 함수를 받고, pool 을 sqlc 에 전달하는 호출을 거부 |
| 단일 권한 판단을 거치지 않는 store 입구(`WriteAsWorker`, `WriteAsLogin`, `ReadSignedIn`, `ReadSignedInBulk`, `ReadPublic`, `ReadPublicSearch`, `ReadReadable`, `standard.SignedIn*`)의 호출 | lint. 허용하는 경우는 `store/api/pipeline/AGENTS.md`, 메서드 목록은 분석기 설정 |

규칙마다 작성하는 위치는 하나이고, 허용 목록을 늘려 검사를 통과시키지 않습니다. 상자의 상태를 변경하지 않고 코드를 이동하면 검사가 실패해 그림과 코드가 함께 변경됩니다.

## 영향

- 배포: 실행 파일 이름과 alembic 26.10 뒤 중단 배포에 맞춰 스크립트와 문서를 변경합니다.
- 열린 PR: 패키지를 이동하는 단계에서 경로 충돌이 생깁니다.
- BEP-1085: `service`, `runtime`, 테스트 규칙을 변경하고 `assembly`, `contract` 는 뺍니다.
- BEP-1096: `providers` 가 구현하는 종류별 interface 는 domain 에 두지 않습니다.
- BEP-1099, 1100: Manager api 가 Storage Proxy 에 보내는 요청으로 파일 하나 읽기를 허용합니다.
- BEP-1097, 1099, 1101, 1103: data source, runtime, auth, log 패키지 위치를 정합니다.

## 구현 순서

1. 규칙과 검사(BAI-3116): 구조도, 첫 단계 규칙, 테스트 정리, audit, store 입구 lint
2. 포트와 `clients`, `providers`, `specbuilder` 이동(1 이후): 외부 호출 목표 해소
3. alembic DB 의 goose 전환(1 이후): alembic DB 목표 해소
4. 합성과 login 을 `<entity>api` 로 이동(2 이후): `siblingimport` 가 Ops 사이 import 검사
5. service 삭제와 서버, periodic, `providers/runtime` 이름 변경(4 이후)

## 참고

- [BEP-1085](BEP-1085-v2-go-code.ko.md): 지금의 계층 규칙
- [BEP-1095](BEP-1095-v2-transition-history.ko.md): 상태 전이 history
- [BEP-1096](BEP-1096-v2-pluggable-implementations.ko.md): 구현 등록
- [BEP-1097](BEP-1097-v2-metrics.ko.md): metric data source
- [BEP-1099](BEP-1099-v2-kubernetes-runtime.ko.md): runtime
- [BEP-1100](BEP-1100-v2-storage-proxy.ko.md): Storage Proxy
- [BEP-1101](BEP-1101-v2-login-methods.ko.md): 로그인 방식
- [BEP-1103](BEP-1103-v2-logs.ko.md): log data source
- [v2 구조 가이드](../docs/architecture/KNOWLEDGE.ko.md)
