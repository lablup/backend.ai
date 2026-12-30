# v2 entity extension 의 데이터 구조

## 목표

엔티티 row 마다 골라 쓰는 구현(entity extension)을 내장과 plugin 구분 없이 interface 로 등록하고, DB 스키마, 쓰기, 읽기, API 가 entity extension 에 관계없이 같은 규칙으로 동작합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| entity extension 등록 | entity extension 등록 경로가 없음(`internal/`) | 내장과 plugin entity extension 이 같은 등록표에 들어가고 row 가 이름으로 참조 | (이슈 미정) |
| entity extension 값 검증 | entity extension 별 값이 검증 없는 json(`migrations/0001_initial_schema.sql`) | 잘못된 값은 필드 경로와 400, 모르는 필드는 거부 | (이슈 미정) |
| 타입이 있는 jsonb | jsonb column 이 `[]byte`(`internal/store/postgres/AGENTS.md`) | store 가 jsonb 를 Go struct 로 읽고 씀 | (이슈 미정) |
| entity extension 목록 조회 | entity extension 과 값의 모양을 알리는 API 가 없음(`api/graphql`) | client 가 엔티티 API 에서 entity extension 마다 값의 JSON Schema 를 받음 | (이슈 미정) |
| entity extension 켜고 끄기 | entity extension 을 끄는 설정이 없음(`internal/`) | 운영자가 끈 entity extension 은 목록, 새 row, 기존 row 의 동작에서 빠짐 | (이슈 미정) |
| entity extension 값 조회 | jsonb 조건이 없음(`internal/store/postgres/search/cond.go`) | 선언한 키의 같음 조건이 index 로 동작 | (이슈 미정) |
| 비밀 값 분리 | 비밀 값이 평문 column(`migrations/0001_initial_schema.sql`) | 비밀 값을 받는 entity extension 의 값이 BEP-1065 형식으로만 저장 | (이슈 미정) |

## 목표가 아닌 것

- plugin 실행 파일의 로드, 버전, 체크섬, `settings` JSON Schema 전달: BEP-1088 에서 다룹니다.
- 암호화 형식, 키 provider, 재암호화: BEP-1065 에서 다룹니다.
- 관측 값과 plugin 이 돌려준 결과(network `options`): BEP-1087 을 따릅니다.
- 엔티티 종류별 동작(registry rescan, 배포 단계, 인증 흐름): 각 엔티티 Epic 에서 정합니다.
- storage proxy 의 volume 설정을 DB 로 옮기는 시점: v2 Storage Proxy BEP 에서 다룹니다.
- entity extension 과 무관한 단일 비밀 값(`users.totp_key` 등): BEP-1065 를 따릅니다.
- 노드에 묶인 구현(가속기)은 `config`, 기본 network driver 는 자원 그룹입니다(BEP-1088).

## 설계

### entity extension 등록과 켜고 끄기

![entity extension interface 와 등록표](BEP-1096/interface.ko.svg)

엔티티 종류마다 entity extension interface 와 등록표 하나를 코드에 두고, 내장 entity extension 은 `app` 이 생성자로 등록하고 plugin entity extension 은 BEP-1088 의 방식으로 로드해 같은 등록표에 넣습니다. 등록표, 값 검증, Go struct 의 JSON Schema 변환은 엔티티 종류와 무관한 공통 부품이고, 종류별 interface 와 entity extension 선언은 그 엔티티의 도메인 패키지에 둡니다. 엔티티 row 가 쓰는 entity extension 이름, 그 값(`settings`), 운영자가 끈 상태는 DB 와 API 로 정하고, `config` 에는 실행 파일 경로와 체크섬처럼 운영 중에 바뀌면 안 되는 값만 둡니다.

| interface 가 제공하는 것 | 의미 |
|---|---|
| 이름 | row 의 entity extension 이름 column 값. 내장과 plugin 이 같은 이름 공간을 씀 |
| `settings` 모양 | 내장은 Go struct, plugin 은 JSON Schema |
| `secret` 모양 | 선택. 비밀 값을 받는 entity extension 만 제공 |
| 검증 | 모양 검사 뒤의 값 규칙. 오류는 필드 경로를 담음 |
| 조회 키 | 같음 조건을 받는 `settings` 키. string, integer, boolean, 최대 8개 |
| 끌 수 있는지 | 기본은 끌 수 있음. 끌 수 없는 entity extension 만 표시(superadmin 의 로컬 비밀번호) |
| 동작 | 엔티티 종류가 정한 method |

![entity extension 켜고 끄기](BEP-1096/enable.ko.svg)

| 켜고 끄기 | 규칙 |
|---|---|
| 저장 | `entity_extensions(kind, name, enabled)`, `(kind, name)` 이 primary key |
| 기본 | row 가 없으면 켜짐. 등록표에 없는 이름의 row 는 무시 |
| 변경 | superadmin API, 감사 기록. 다른 api replica 는 NOTIFY 로 받음 |
| 목록 | 꺼진 entity extension 은 빠짐. superadmin 은 켜짐 상태와 함께 모두 봄 |
| 쓰기 | 꺼진 entity extension 으로 row 를 만들거나 entity extension 을 변경하면 400 |
| 기존 row | 남고 그 entity extension 의 동작(registry rescan, 인증 provider 의 로그인)은 건너뜀. 응답에 꺼짐으로 보임 |
| 끌 수 없는 entity extension | 끄는 요청은 400 |

기각한 대안: 내장 entity extension 은 모양마다 column 과 CHECK, plugin 은 `plugin` column. 검증과 API 가 두 벌이 되고 내장 entity extension 을 plugin 으로 옮기면 column 이 변경됩니다(Kubernetes in-tree volume 의 CSI migration).

기각한 대안: 등록 정보를 DB 테이블에 둠. api replica 마다 배포한 버전이 다르면 서로의 등록 정보를 덮어씁니다.

기각한 대안: 설정 파일의 허용, 차단 목록(main plugin 로더의 `allowlist`, `blocklist`). 변경하려면 모든 replica 의 파일을 수정하고 재기동해야 하고, 화면에서 변경할 수 없습니다.

### DB 스키마

![공통 column, settings, secret](BEP-1096/columns.ko.svg)

조회, 정렬, 묶기, unique, FK 에 쓰는 값은 일반 column 이고, entity extension 코드만 읽는 값은 `settings jsonb` 입니다. 비밀 값을 받는 entity extension 이 있는 엔티티만 `secret text` column 을 두고, 비밀 값을 위한 jsonb 는 두지 않습니다. DB 는 entity extension 이름과 `settings` 의 모양을 확인하지 않습니다.

| 값 | 두는 곳 |
|---|---|
| 조회, 정렬, 묶기, unique 에 쓰는 값 | 일반 column. 여러 entity extension 이 함께 쓰면 공통 column |
| 다른 엔티티를 참조하는 값 | FK column. jsonb 에 두지 않음(`migrations/AGENTS.md`) |
| entity extension 이름 | `varchar NOT NULL`. 기존 이름(`type`, `driver`), 생성 column 으로 두지 않음 |
| entity extension 코드만 읽는 값 | `settings jsonb NOT NULL DEFAULT '{}'`, 객체와 크기 상한(8KB) CHECK. 상태 값, 관측 값, 자주 바뀌는 값은 두지 않음 |
| 비밀 값 | `secret text NULL`. 서버 정보와 수명이 다르면 자격증명 엔티티로 분리 |
| entity extension 자리가 여럿 | 자리마다 `<자리>` 와 `<자리>_settings`(`scheduler`, `agent_selector`) |
| 조회 키 | `settings` 에 `jsonb_path_ops` GIN index 하나 |

| 이 규칙을 따르는 엔티티 종류 | entity extension |
|---|---|
| container registry | docker, harbor, gitlab, github, ecr 등 |
| artifact registry | huggingface, reservoir |
| storage, ingress gateway | object storage, vfs, storage proxy volume. ingress gateway 의 종류(BEP-1092) |
| notification channel, idle checker | webhook, email. session lifetime, network, utilization |
| 배포 전략 | rolling, blue green |
| 인증 provider | 로컬 비밀번호, OIDC, SAML, LDAP, webhook |
| scheduling profile | scheduler, agent selector(BEP-1098) |

기각한 대안: entity extension 마다 1:1 테이블(main 의 artifact registry). entity extension 을 더할 때마다 테이블과 조인이 늘고 plugin entity extension 은 테이블을 만들 수 없습니다.

### 쓰기와 읽기

![settings 와 secret 의 쓰기와 읽기](BEP-1096/readwrite.ko.svg)

쓰기는 API 가 entity extension 으로 `settings` 와 `secret` 을 검증한 뒤 store 만 하고, `secret` 은 entity extension struct 전체를 JSON 으로 만들어 BEP-1065 형식으로 암호화합니다. 읽기는 store 가 entity extension 이름으로 struct 를 골라 decode 하고 모르는 필드는 오류로 하며, `secret` 은 그 값을 쓰는 동작의 store 함수만 복호화합니다. 모양이 하나로 정해진 jsonb column 은 sqlc override 로 Go struct 를 받습니다.

| 항목 | 규칙 |
|---|---|
| 수정 | `settings` 는 전체 교체. `secret` 은 store 가 복호화, 합치기, 암호화 |
| `secret` 의 빠진 칸 | 기존 값 유지. `null` 은 지움 |
| entity extension 이 없는 row | plugin 을 뺀 경우 row 는 남고 응답에 entity extension 없음으로 보임 |
| 감사 기록 | `settings` 는 값, `secret` 은 바뀐 칸 이름만 |
| 기존 평문 | migration 은 표식 없는 평문으로 옮기고 BEP-1065 재암호화가 변경 |
| 모양 변경 | migration 후 모든 row 를 entity extension struct 로 decode 하는 DB 테스트 |
| 변경 반영 | api replica 가 NOTIFY 로 변경을 받아 entity extension 인스턴스를 다시 만듦 |

기각한 대안: 공용 `secrets` 테이블에 키마다 row(Grafana 통합 secret). 소유자 FK 를 걸 수 없고 여러 row 를 함께 변경해야 합니다.

### API

![entity extension 목록과 settings 조건](BEP-1096/api.ko.svg)

entity extension 이름은 문자열 필드이고 `settings` 는 GraphQL `JSON` scalar(객체만)와 REST `type: object` 이며, `secret` 은 입력에만 있고 응답은 채워진 칸 이름 `secretFields` 입니다. entity extension 목록은 엔티티 API 마다 그 종류의 entity extension 이름, 내장 여부, 켜짐 상태, `settings` 와 `secret` 의 JSON Schema 를 돌려주고 WebUI 는 그것으로 입력 화면을 만들며, 엔티티 종류를 가로지르는 공통 목록 API 는 두지 않습니다. `settings` 조건은 조회 키의 같음 조건만 받아 search 틀이 `settings @> '{"<키>": <값>}'` 로 변환하고, 정렬과 pagination 은 공통 column 으로만 합니다.

| 조회 | 규칙 |
|---|---|
| 같음, 목록 중 하나 | 선언한 조회 키만. GIN index 가 후보 row 를 좁힘 |
| 범위, 부분 일치, 정렬, 묶기 | 공통 column. 내장 entity extension 의 키는 공통 column 이나 생성 column 으로 올림 |
| pagination | 공통 column 정렬과 id 의 cursor. GIN 은 순서를 제공하지 않음 |
| 선언하지 않은 키 | 400 |
| 여러 키 | AND. entity extension 이름 조건 없이도 같은 키를 선언한 entity extension 의 row 가 대상 |
| `secret` | 조건, 정렬에 쓰지 않음 |

기각한 대안: 선언한 키를 펼친 검색 테이블(Backstage catalog). 쓰기마다 키 수만큼 row 를 다시 쓰고, entity extension 별 값으로 정렬하는 요구가 없습니다.

## 영향

- WebUI: entity extension 별 입력 칸을 entity extension 목록의 JSON Schema 로 만듭니다.
- API: entity extension 이름 필드가 GraphQL enum 에서 문자열로 바뀝니다.
- BEP-1088: entity extension 선택과 값이 설정 파일에서 DB 로 옮겨 갑니다.
- 운영자: 기본으로 넣은 entity extension 을 superadmin API 로 끌 수 있습니다.
- 인증: superadmin 의 로컬 비밀번호 로그인은 끌 수 없고, TOTP 는 entity extension 이 아닌 인증 정책입니다.
- 운영 SQL: `settings` 안의 값으로 찾는 SQL 은 `@>` 를 씁니다.

## 구현 순서

1. 기반: 타입이 있는 jsonb, 등록표와 값 검증, 조회 키, `secret`, 켜고 끄기
2. container registry: 자격증명과 비밀 값 분리, `extra` 를 `settings` 로, entity extension 목록
3. 나머지 엔티티: 엔티티마다 이전하고, plugin 이 있는 종류는 plugin JSON Schema 를 받는 경로를 더함

## 참고

- [BEP-1065](BEP-1065-encrypted-secret-key-storage.ko.md): 비밀 값의 저장 형식과 키 provider
- [BEP-1085 DB 와 API](BEP-1085/db-api.ko.md): store, sqlc, search 틀
- [BEP-1087](BEP-1087-v2-worker.ko.md): 관측 값의 jsonb
- [BEP-1088](BEP-1088-v2-extension-points.ko.md): plugin 실행 방식
- [BEP-1093](BEP-1093-v2-credentials.ko.md): v2 자격 증명
