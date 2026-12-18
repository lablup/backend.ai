<!-- context-for-ai
type: master-bep
scope: v2 확장 지점(plugin)의 종류별 방식, 조립, 설정, 배포, main entry point 대응
detail-docs: [mechanisms.ko.md, webhook.ko.md, entrypoints.ko.md]
key-constraints: [init() 등록과 DI 라이브러리 없이 app 에서 조립, WASM 은 결정만 내리는 종류의 파일럿, 가속기 interface 는 BEP-1091]
phases: 3
-->

# v2 확장 지점

## 목표

v2 의 plugin 종류마다 붙이는 방식이 정해지고, 운영자가 설정 파일(`config`)로 plugin 을 배포하며 entity extension 선택과 값은 DB 로 정합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 종류별 방식과 조립 | plugin 을 붙이는 코드가 없음(`internal/` 은 `doc.go`, `dbtest`, `example` 만) | `app` 이 구현을 종류별 등록표에 넣어 조립하고 `init()` 등록이 없음 | BAI-1726 |
| go-plugin 서브프로세스 | plugin 프로세스를 띄우는 코드가 없음(`internal/` 은 `doc.go`, `dbtest`, `example` 만) | 체크섬이 맞는 plugin 바이너리를 띄우고 프로토콜 번호가 다르면 기동이 멈춤 | BAI-1726 |
| HTTP webhook 호출 | webhook 을 호출하는 코드가 없음(`internal/` 은 `doc.go`, `dbtest`, `example` 만) | timeout 과 실패 정책대로 호출하고 서명을 검증 | BAI-1726 |
| main entry point 대응 | v2 에 entry point 그룹의 대응이 없음(`cmd/` 는 `doc.go` 만) | 모든 그룹이 v2 종류 하나나 삭제로 대응 | BAI-1726 |

## 목표가 아닌 것

- 가속기 plugin 의 interface, CDI, DRA: BEP-1091 에서 다룹니다.
- Storage Proxy 의 volume backend interface: 나중에 추가할 v2 Storage Proxy BEP 에서 다룹니다.
- 계층, `app` 조립, 금지 목록: BEP-1085 에서 다룹니다.
- 인증 계약: 토큰과 쿠키 세션은 BEP-1084 와 BEP-1086, SSO 와 TOTP 는 BEP-1101 에서 다룹니다.
- WASM 의 정식 지원: 파일럿 결과 후에 다룹니다.
- 외부 고객이 쓰는 plugin 의 이전: 사용 현황을 확인한 후에 다룹니다.

## 문서 목록

| 문서 | 내용 |
|---|---|
| [방식별 계약](./BEP-1088/mechanisms.ko.md) | 네 방식의 격리와 호출, 배포, 버전 |
| [webhook 정책](./BEP-1088/webhook.ko.md) | timeout, 실패 정책, 서명, 재시도 |
| [entry point 대응](./BEP-1088/entrypoints.ko.md) | main 의 그룹마다 v2 종류나 삭제 |

## 설계

### 종류별 방식

![확장 지점 종류별 방식](BEP-1088/ext-kinds.ko.svg)

종류마다 내장 Go, go-plugin 서브프로세스, HTTP webhook 중에서 고르고 WASM 은 결정만 내리는 종류에서 파일럿으로 시험합니다. 호스트가 호출하는 interface 는 사용하는 쪽 패키지에 Go 로 정의하고 어떤 방식도 같은 interface 를 구현합니다.

| 종류 | 방식 | 이유 |
|---|---|---|
| 인증 | 내장 Go(OIDC, TOTP, 개인 토큰), 외부 인증 서비스는 webhook | 로그인과 토큰 확인 때 호출하는 경로 |
| 가속기 | 내장 Go, 제조사는 go-plugin | 노드의 장치와 드라이버에 접근(BEP-1091) |
| 네트워크 | 내장 Go(overlay, host), 필요하면 go-plugin | 컨테이너 네트워크 조작, 세션마다 호출 |
| scheduler, agent selector | 내장 Go 전략, WASM 파일럿 | 메모리의 snapshot 으로 결정만 내림 |
| storage backend | 내장 Go, 외부는 go-plugin | 파일시스템과 쿼터에 접근 |
| 이벤트, 알림 | webhook | 외부 서비스로 보내고 결과를 쓰지 않음 |
| artifact verifier | 내장 Go, WASM 파일럿 | 파일 내용으로 결정만 내림 |

### 조립과 설정

![plugin 조립](BEP-1088/ext-assembly.ko.svg)

`app` 이 내장 구현을 생성자로 만들고 plugin 은 `config` 의 실행 파일로 로드해 종류별 등록표에 넣으며, `init()` 등록과 DI 라이브러리는 BEP-1085 에 따라 쓰지 않습니다. 엔티티 row 마다 고르는 entity extension 과 그 값(`settings`)은 DB 와 API 로 정합니다(BEP-1096). `config` 는 컴포넌트의 설정 파일로 운영 중에 바뀌면 안 되는 값만 두며 etcd 를 쓰지 않습니다.

| 항목 | 두는 곳 |
|---|---|
| 노드에 묶인 구현(가속기)의 사용 목록과 순서 | `config` |
| 기본 network driver | 자원 그룹의 `network_driver`(API 로 정함, 비면 network 를 만들지 않음). 이름은 형식만 검증하고 지금의 Kubernetes runtime 은 driver 를 보지 않음 |
| `dir` | `config`. go-plugin 바이너리와 WASM 파일을 찾는 디렉터리 |
| `sha256` | `config`. go-plugin 바이너리마다 기대하는 체크섬 |
| 엔티티 row 의 entity extension 이름 | DB(BEP-1096) |
| entity extension 의 값(webhook `url`, `timeout`, `failure_policy` 포함) | DB 의 `settings`, 비밀 값은 `secret`(BEP-1096) |

기각한 대안: 구현이 `init()` 으로 스스로 등록. BEP-1085 가 금지하고 어떤 구현이 켜지는지 `app` 에서 보이지 않습니다.

## 영향

- 운영자: plugin 파일은 `dir`, 체크섬은 `config`, entity extension 과 그 값은 API 로 정합니다.
- main 의 Python plugin: v2 에서 그대로 로드되지 않으며 entry point 그룹마다 대응이 정해집니다.
- 가속기 plugin(BEP-1091)과 Storage Proxy: 이 BEP 의 방식과 버전 규칙을 따릅니다.

## 구현 순서

1. 조립 규칙과 종류 interface 틀: 내장 구현을 등록표에 넣는 `app` 조립(이슈 미정)
2. go-plugin 로더와 webhook 호출기: 체크섬과 프로토콜 번호 검사, timeout 과 실패 정책 동작(이슈 미정)
3. WASM 파일럿: agent selector 하나를 `.wasm` 로 로드(이슈 미정)

## 참고

- BEP-1084 v2 전체 아키텍처
- BEP-1085 v2 Go 코드 구조
- BEP-1091 v2 가속기 plugin
- BEP-1096 v2 entity extension 의 데이터 구조
- Caddy `xcaddy`, CoreDNS `plugin.cfg`, OpenTelemetry `ocb`: 컴파일 포함의 선례
- HashiCorp go-plugin: 서브프로세스 방식의 선례
- Kubernetes admission webhook, Envoy ext_authz: webhook 정책의 선례
- wazero, Extism, proxy-wasm, OPA WASM: WASM 의 선례
- kube-scheduler-wasm-extension: scheduler 확장 선례
