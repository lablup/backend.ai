# v2 개발 방식

## 목표

Go 로 대체하는 Manager, 에이전트, Storage Proxy 를 장기 개발 브랜치 `v2` 에서 개발하고, 대체가 끝난 시점에 `main` 으로 한 번에 반영합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| goose 와 DB schema | goose 실행기가 없음(`go.mod`) | goose 가 migration 을 실행하고 0001(alembic head)이 첫 migration | BAI-1699 |
| PR gate | DB 테스트의 PR 차단이 없음(`.github/workflows/ci.yml`) | DB 테스트가 PR 을 차단 | BAI-1700 |
| 같은 기준 검사 | Go 판에서 통과하는 API 계약 테스트가 없음(`tests/integration/`) | 같은 계약 테스트가 Python 판과 Go 판에서 통과 | BAI-1012 |
| WebUI 호환 검사 | Go 스키마가 WebUI 를 깨는지 보는 도구가 없음(`tools/apischema`) | WebUI `v2` 브랜치가 Go 스키마에 대해 relay-compiler 로 컴파일됨 | BAI-1704, BAI-1012 |
| 전환과 릴리스 | `v2` → `main` 전환 절차와 프리뷰 릴리스 절차가 없음(`.github/workflows/release.yml`) | 검증과 전환 단계를 통과해 머지 커밋 하나로 반영하고 프리뷰 운영 후 정식 버전 릴리스 | (이슈 미정) |

## 목표가 아닌 것

- kernel entrypoint: BEP-1090, 가속기 plugin: BEP-1091, 앱 접근: BEP-1092 에서 다룹니다.
- webserver: 기능을 Manager api 와 WebUI 정적 컨테이너로 이관합니다. BEP-1084 에서 다룹니다.
- client, CLI: Go CLI 와 OpenAPI 생성 client 를 새로 만듭니다. 별도 Epic 에서 나란히 진행합니다.
- account manager: 첫 릴리스 범위 밖입니다.
- 원격 Kubernetes 클러스터: 첫 릴리스 범위 밖입니다.
- Go 코드 구조(층, 조립, DB 접근, 테스트 규칙): BEP-1085 v2 Go 코드 구조(BAI-1220)에서 다룹니다.

## 설계

### 브랜치와 `main` 동결

![브랜치와 main 동결](BEP-1083/branch-freeze.ko.svg)

`main` 은 버그 수정만 받고 `v2` 로 동기화하지 않습니다. `v2` 는 대체가 끝난 시점에 `main` 으로 머지 커밋 하나로 반영합니다. Manager, 에이전트, Storage Proxy 를 수정하는 버그 수정 PR 에는 레이블 `require:v2-port` 를 붙이고, 같은 수정을 `v2` 의 Go 코드에 반영합니다.

| 항목 | 규칙 |
|---|---|
| Python 기능 개발 | 멈춤 |
| alembic migration | 멈춤. CI 가 `main` 대상 PR 의 새 alembic migration 파일을 거부 |
| 버그 수정 | 허용. Manager, 에이전트, Storage Proxy 를 수정한 경우 레이블 `require:v2-port` |
| schema 변경이 꼭 필요한 버그 수정 | 사용자 승인 후 레이블 `allow:alembic-migration`. 같은 변경을 `v2` goose migration 에도 추가 |

### `v2` 의 범위, 빌드, DB schema

![v2 의 범위, 빌드, DB schema](BEP-1083/v2-scope.ko.svg)

`v2` 에는 Python 이 없습니다. 빌드, 코드 생성, lint, 테스트는 go 도구로 하며 도구 버전은 `go.mod` 의 tool 지시어로 고정합니다.

| 항목 | 내용 |
|---|---|
| 지움 | `src/`, Python 테스트, script, 도구, Pants 와 Python 빌드 파일, Python service Docker 이미지, 구성 요소 설정, `fixtures/`, `docs/` |
| 남김 | `seeds/`, `proposals/`, `glossary/`, changelog 이력, 관측 설정, `docker-compose.halfstack-main.yml`, `api/legacy/` 의 API 계약 파일 |
| 저장소 루트 | `go.mod`(모듈 `github.com/lablup/backend.ai`), `cmd/`, `internal/`, `api/`, `migrations/` |
| CI | `v2` 에는 Go job 만 있음. `.py` 파일, `pants.toml`, `BUILD`, `pyproject.toml` 이 다시 생긴 경우 CI 실패 |
| PR gate | DB 테스트가 PR 을 차단. `tests/integration/` 은 별도 job 으로 실행. 테스트 캐시는 main push 에서만 저장하고 PR 은 복원만 함. `-trimpath` 를 고정 |

| DB schema | 규칙 |
|---|---|
| 첫 migration | `0001_initial_schema.sql` 은 `v2` 생성 시점의 alembic head |
| 파일 형식 | 0001 을 첫 v2 릴리스 전에 goose 형식(`-- +goose Up`)으로 한 번 변환. 그 뒤 0001 수정 금지 |
| 번호 | 파일 이름의 번호(`0001_`)가 goose 버전. schema 변경은 새 파일 |
| 실행기 | goose 가 embed FS 의 migration 을 실행 |
| 업그레이드 | `migrate schema`, `migrate import` 는 검증과 전환 단계 |

### 작업 순서와 WebUI 호환

![작업 순서와 WebUI 호환](BEP-1083/work-stages.ko.svg)

언어와 무관한 API 계약 테스트로 Python 판과 Go 판을 같은 기준으로 검사합니다.

| 단계 | 내용 | 끝나는 기준 |
|---|---|---|
| 1. 기반 | BEP-1084, 이 BEP 개정, 초기 셋업 | 엔티티 하나가 REST, GQL, service, store, migration, 테스트 4종, depguard(BEP-1085), PR gate 를 통과 |
| 2. API 전체 | 모든 엔티티를 기반 단계의 틀로 옮김. api 는 의도를 DB 에 기록(이벤트, 인증 틀 포함) | WebUI `v2` 브랜치가 Go 스키마에 대해 relay-compiler 로 컴파일됨, 시나리오의 API row 통과 |
| 3. worker 붙이기 | worker 틀 위에 reconciler 를 하나씩(runtime 은 fake → Kubernetes → bare-metal), reporter, Storage Proxy. SSO 와 TOTP 는 BEP-1101(BAI-2489)에서 따로 진행. Go CLI 는 별도 Epic 에서 나란히 진행 | reconciler 마다 해당 시나리오 row 통과 |
| 4. 검증과 전환 | 시나리오 전체(`tests/integration/`), 부하, `migrate`, Helm chart, 문서, `v2` → `main` 전환 | 시나리오 전체와 업그레이드 시나리오 통과, `v2` 가 머지 커밋으로 `main` 에 반영 |

Go 는 v2 API 만 제공하고, WebUI 호환은 아래 검사로 확인합니다.

| 항목 | 규칙 |
|---|---|
| 스키마 원본 | 모든 엔티티의 스키마를 한 번에 선언한 뒤 엔티티별 Story 가 resolver 와 handler 를 구현함. BEP-1086 의 표준 동작 이름과 모양으로 새로 씀. GQL 이름에 `V2` 접미사를 붙이지 않음. handler 가 없는 REST 경로는 404 를 반환하고, resolver 가 없는 GQL 필드는 구현되지 않음 오류로 답하며, legacy 파일에서 코드를 생성하지 않음 |
| legacy 스키마 | 스냅숏을 엔티티별 파일로 한 번 나눠 `api/legacy/` 에 둠. 스키마 선언이 새 스키마가 대체한 엔티티의 legacy 파일을 삭제하고, 남은 legacy 의 참조를 새 타입으로 변경함. 스냅숏 원본 파일은 차이 검사 기준으로 남김 |
| 스키마 차이 검사 | `apischema compat` 가 새 스키마와 남은 legacy 파일을 합친 스키마를 스냅숏 원본과 비교해 깨지는 변경을 출력함. 보고서이고 종료 코드는 0 |
| `relay-compiler` 검사 | `scripts/check-webui-relay.sh` 가 WebUI `v2` 브랜치의 `relay-compiler` 를 합친 GQL 스키마에 실행함. WebUI `v2` 브랜치는 최신 main 에서 땀 |
| 상태 값과 사용 중단 항목 | 옛 상태 값(`status`, `isActive`)과 사용 중단 필드와 동작(이름 기반 사용 중단 mutation 포함)은 새 스키마에 넣지 않음. 각각 깨지는 변경으로 출력되어 WebUI Epic 의 작업 항목이 됨 |
| 깨지는 변경 | 스키마 변경이 차이 출력과 relay-compiler 결과를 PR 본문에 남기고, 깨지는 변경마다 WebUI Epic 에 작업 항목을 추가함. WebUI 는 `v2` 브랜치에서 수정하고 PR 의 base 는 `v2` |
| WebUI 화면 | 뷰를 먼저 변경하지 않고 깨진 곳만 수정 |

### 전환 절차와 릴리스

![전환 절차와 릴리스](BEP-1083/switch-over.ko.svg)

전환은 아래 순서로 하고, 머지와 릴리스를 분리합니다.

| 순서 | 작업 |
|---|---|
| 1 | `main` 을 잠시 동결 |
| 2 | 전환 브랜치에서 `main` 머지. 수정/삭제 충돌은 삭제로 정리하고, `main` 이 추가한 파일 때문에 되살아난 디렉터리를 다시 삭제 |
| 3 | 충돌 목록으로 버그 수정의 Go 반영(`require:v2-port`)을 대조 |
| 4 | `v2` → `main` PR 을 만들고 머지 커밋으로 머지 |
| 5 | 프리뷰 운영 후 정식 버전 릴리스. LTS 는 Python 릴리스 브랜치가 맡음 |

## 영향

- WebUI 개발자: 스키마 변경이 WebUI Epic 에 추가한 깨지는 변경마다 WebUI `v2` 브랜치에서 수정합니다.
- 운영자: schema 변경 도구가 alembic 에서 goose 로 바뀝니다.

## 구현 순서

1. goose(기반 단계): goose 가 migration 을 실행하고 0001 이 첫 migration(BAI-1699)
2. PR gate(기반 단계): DB 테스트가 PR 을 차단(BAI-1700)
3. WebUI 호환 검사(기반 단계): 스키마 차이 출력, `relay-compiler` 실행 동작(BAI-1704)
4. API 전체 단계: WebUI `v2` 브랜치가 Go 스키마에 대해 `relay-compiler` 로 컴파일됨(BAI-1012)
5. worker 붙이기 단계: reconciler 가 시나리오 row 통과(BAI-1013). SSO, TOTP: BEP-1101(BAI-2489)
6. Storage Proxy(worker 붙이기 단계): 시나리오 row 통과(BAI-1014)
7. 검증과 전환 단계: 시나리오 전체 통과 후 `v2` 가 `main` 에 반영(이슈 미정)

## 참고

- BEP-1084 v2 전체 아키텍처, BEP-1085 v2 Go 코드 구조(BAI-1220)
- BAI-1685: 이 BEP 의 작성 이슈
