# v2 전체 아키텍처

> BEP 번호 1084 는 `proposals/README.md` 의 다음 번호로 예약할 번호입니다.

## 목표

v2 의 모든 컴포넌트를 Go 로 다시 쓰고, bare-metal 과 Kubernetes 에서 같은 sokovan 흐름으로 세션을 실행하며, 컴포넌트 사이를 HTTP 와 Postgres 만으로 연결합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 컴포넌트 구성과 경계 | manager 하나, Python agent, Callosum RPC(`agent/server.py`) | manager api, worker, agent gateway, node agent 가 Go 로 동작 | BAI-1219 |
| 컴포넌트 사이 HTTP 와 webhook | Redis, etcd 를 거치는 경로 23개 | 컴포넌트가 Redis, etcd 없이 기동하고 세션 하나가 끝까지 실행됨 | BAI-1219 |
| runtime interface 와 두 구현 | Kubernetes 백엔드는 PoC(`agent/kubernetes/`) | 같은 sokovan 호출로 bare-metal 과 Kubernetes 세션이 실행됨 | BAI-1219 |
| Kubernetes 객체 대응 | 대응 규칙이 없음 | interactive, batch, deployment 가 정한 객체로 만들어짐 | BAI-1219 |
| 이벤트 전달과 재조회 | Redis stream 과 SSE(`manager/event_dispatcher/`) | api replica 여럿이 같은 이벤트를 GQL subscription 으로 전달 | BAI-1219 |
| 서비스 등록 | 등록 이벤트로 채우는 `service_catalog` | 컴포넌트가 manager api 에 HTTP 로 등록하고 heartbeat | BAI-1219 |
| 앱 접근과 webserver 제거 | app proxy 자체 DB, Python webserver | Kubernetes 는 Envoy Gateway, bare-metal 은 Go App Proxy 로 접근 | BAI-1219 |

## 목표가 아닌 것

- API 필드의 세부 변경: v2 API 영향 분석(RP-303)과 후속 API BEP 에서 다룹니다.
- 브랜치, 동결, 전환 절차: BEP-1083 에서 다룹니다.
- storage proxy 내부(quota, 제조사 API, 파일 전송): BEP-1078 에서 다룹니다.
- Jupyter 가 없는 이미지의 대화형 실행: v2 첫 릴리스에서 지원하지 않습니다.
- Kubernetes 1.36 이하와 Kueue 연동: 고객이 확인되는 경우 따로 다룹니다.
- agent gateway 이중화: 1차는 사이트마다 하나이고 이중화는 따로 다룹니다.
- tpu, ipu, warboy, hyperaccel 가속기: 고객 수요를 확인한 후 다룹니다.

## 설계

### 컴포넌트와 연결

![v2 컴포넌트 구성](BEP-1084/bep-components.ko.svg)

manager 는 api 와 worker 로 나누고 DB(Postgres)는 manager 만 씁니다. 컴포넌트 사이는 HTTP 요청과 webhook 만 쓰며 MQ, Redis, etcd 를 두지 않습니다. bare-metal 노드는 agent gateway 로 먼저 연결하므로 NAT 안쪽 사이트도 동작합니다.

| 컴포넌트 | 역할 |
|---|---|
| manager api | HTTP API, GQL subscription, ext_authz, index.html, `/config.toml`, `/version.json` |
| manager worker | sokovan, runtime interface, HTTPRoute 와 App Proxy route 쓰기 |
| agent gateway | bare-metal 사이트마다 하나, 요청 전달, 이벤트 webhook |
| node agent | bare-metal 노드마다 하나, 컨테이너, 장치(CDI), commit, 멀티노드 네트워크(BEP-1079) |
| kernel runner | kernel 안의 Go 정적 바이너리, 앱, 터미널(ttyd), 활동 보고 |
| storage proxy | vfolder 디렉터리, quota, 파일 전송(사용자와 직접) |
| App Proxy | bare-metal 의 앱 전달, Kubernetes 에서는 Envoy Gateway 가 대신함 |

| 연결 | 방식 |
|---|---|
| 노드 → manager | node agent → agent gateway(WebSocket) → manager api(webhook) |
| 서비스 찾기 | `service_catalog` 하나, HTTP 등록과 heartbeat, Kubernetes 는 Service DNS 등록 |
| 업로드, 다운로드 토큰 | manager 가 비대칭 키로 서명하고 storage proxy 가 공개 키로 검증 |
| 지표 | Prometheus 수집, NAT 안쪽 사이트는 사이트 안 Prometheus agent 의 remote_write |

기각한 대안: Callosum, gRPC 같은 별도 RPC. HTTP 계약 하나로 bare-metal 과 Kubernetes 를 맞춥니다.

### runtime interface 와 두 구현

![runtime interface 와 두 구현](BEP-1084/bep-runtime.ko.svg)

sokovan 은 지금처럼 호출하고 kernel 이벤트를 받으며, 그 아래 구현만 자원 그룹의 runtime 종류(`driver`)로 고릅니다. bare-metal 은 sokovan 이 노드를 고르고, Kubernetes 는 sokovan 이 quota, fair share, 승인만 맡고 kube-scheduler 가 노드를 고릅니다. Kubernetes 에서는 노드별 남은 자원으로 들어갈 노드가 있는 경우에만 요청하고 고른 노드는 선호 조건으로만 전달합니다.

| 동작 | bare-metal | Kubernetes |
|---|---|---|
| 이미지 준비 | node agent 가 pull | kubelet 이 pull, 상태는 Pod 상태에서 만듦 |
| kernel 생성 | gateway 를 거쳐 node agent 가 컨테이너 생성 | 아래 객체 생성, 여러 Pod 는 Workload API 로 gang 배치 |
| kernel 삭제, 목록 | gateway 를 거쳐 node agent | 객체 삭제, label 로 목록 |
| 이벤트 | gateway webhook | informer watch, 클러스터마다 worker 하나가 맡음 |
| agent id | 설정한 id | `<클러스터 참조>_<노드 이름>` |
| 장치 | node agent 의 가속기 plugin(Go, CDI) | DRA 와 제조사 driver, 분할 GPU 는 NVIDIA DRA driver, 슬롯 → device class 대응 |

| Backend.AI 단위 | Kubernetes 객체 |
|---|---|
| interactive session | Pod |
| batch session | Job |
| replica group | Deployment + Service, drain 은 readinessGates condition |
| deployment | HTTPRoute, group 비율은 backendRefs weight |
| 리비전 | group Deployment 의 ReplicaSet, Pod template annotation 의 리비전 id |

기각한 대안: CRD 와 operator, 클러스터마다 cluster agent. 기준 상태가 manager DB 하나이므로 worker 가 kube-apiserver 를 직접 호출합니다.

### 상태와 이벤트

![상태와 이벤트 경로](BEP-1084/bep-events.ko.svg)

기준 상태는 manager DB 하나이고, worker 는 허용된 전이 함수와 조건부 update 로만 상태를 변경합니다. 이벤트 행은 `pg_current_xact_id()` 를 함께 저장하고, api replica 는 LISTEN/NOTIFY 로 id 를 받아 내용을 DB 에서 읽습니다. 다시 연결한 replica 는 (xact id, 이벤트 id) cursor 이후를 `pg_snapshot_xmin` 앞까지 다시 읽습니다.

| 항목 | 규칙 |
|---|---|
| LISTEN 연결 | replica 마다 하나, pool 과 PgBouncer 를 거치지 않는 직접 연결 |
| 재조회가 멈춘 경우 | `idle_in_transaction_session_timeout` 설정, 기준을 넘는 경우 여유 구간과 중복 제거 |
| 놓친 webhook | worker 가 kernel 목록을 받아 DB 와 비교 |
| 클라이언트 이벤트 | GQL subscription 하나, SSE `/events/session`, `/events/background-task` 는 제공하지 않음 |

기각한 대안: Redis stream, etcd watch. MQ 없이 Postgres 하나로 상태와 이벤트를 다룹니다.

### 앱 접근과 인증

![앱 접근 경로](BEP-1084/bep-app-access.ko.svg)

Kubernetes 는 worker 가 쓴 HTTPRoute 와 Envoy Gateway, manager api 의 ext_authz 로 앱에 접근하고, bare-metal 은 같은 계약의 Go App Proxy 를 씁니다. SSH, VNC, RDP 는 runner 의 WebSocket 터널을 기본으로 하고 포트 모드도 제공합니다. webserver 는 없애고 로그인 세션은 manager DB 와 HttpOnly 쿠키로 옮깁니다.

| 항목 | 규칙 |
|---|---|
| HTTPRoute 단위 | 세션 하나에 하나, deployment 하나에 하나 |
| 포트 모드 | 설치 때 정한 포트 pool 을 TCP listener 로, IP 허용 목록과 앱 자체 인증 |
| 서빙 접근 토큰 | `<행 id>.<비밀 부분>`, DB 에는 hash, id 로 찾아 상수 시간 비교 |
| 마지막 접근 | runner 의 연결 활동 보고, ext_authz 는 WebSocket 을 열 때 한 번만 호출됨 |
| 정적 파일 | Kubernetes 는 정적 컨테이너, bare-metal 은 api 바이너리 |
| 로그인 세션 | manager DB, HttpOnly 쿠키만, `X-BackendAI-SessionID` 헤더 없음 |

기각한 대안: bare-metal 의 Envoy + xDS. 운영 구성 요소가 늘어 Go App Proxy 로 같은 계약을 따릅니다.

## 영향

- webui: v2 브랜치에서 함께 변경합니다. SSE 대신 GQL subscription, 쿠키만 씁니다.
- 설치: Redis, etcd 가 없어집니다. bare-metal 은 Docker 28.3 이상이 필요합니다.
- Kubernetes: 1.37 이상, 전용 노드 pool, Envoy Gateway, DRA driver 가 필요합니다.
- Postgres 운영: LISTEN 용 직접 연결과 idle in transaction 시간 제한이 필요합니다.
- 업그레이드: 업그레이드 지점에서 `migrate schema`, `migrate import` 로 옮깁니다.
- BEP-1083: 비목표(webserver, app proxy, kernel runner 를 남김)를 이 BEP 에 맞춰 수정합니다.

## 구현 순서

1. manager api 와 worker: Postgres 이벤트 행, LISTEN/NOTIFY, `service_catalog` 등록
2. runtime interface 와 Kubernetes interactive: Pod 생성, informer 이벤트, 적합 계산
3. bare-metal 실행: agent gateway, node agent, Go kernel runner, 가속기 plugin
4. Kubernetes batch, deployment: Job, replica group Deployment, HTTPRoute
5. 앱 접근: Envoy Gateway, ext_authz, Go App Proxy, 서빙 접근 토큰, 터널, 포트 모드
6. webserver 제거: 로그인 세션 DB, 쿠키, 정적 파일, webui 이벤트 전환
7. 업그레이드: `migrate schema`, `migrate import`, schema 비교 확인

## 참고

- RP-282 v2 전체 아키텍처 권장안과 다른 서비스 사례
- RP-283 v2 노드 쪽 컴포넌트의 기존 동작과 v2 제공 동작 비교
- RP-303 v2 API 영향 분석
- BEP-1078 storage proxy 개선, BEP-1079 VXLAN overlay 클러스터 네트워크, BEP-1083 v2 개발 방식
- Kubernetes Workload API, gang scheduling(1.37 beta)
