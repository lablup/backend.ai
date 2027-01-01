# v2 전체 아키텍처

## 목표

v2 의 Manager api 와 worker, agent gateway, cluster gateway, node agent, Storage Proxy, kernel entrypoint 를 Go 로 다시 작성하고, bare-metal 과 Kubernetes 에서 같은 sokovan 흐름으로 세션을 실행하며, 컴포넌트 사이를 HTTP, WebSocket, Postgres 로만 연결하고 컴포넌트 토큰으로 인증합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 컴포넌트 구성, gateway 연결과 service 등록 | 분리된 api, worker, gateway, node agent, kernel entrypoint 가 없음(`cmd/` 는 `doc.go` 만) | 컴포넌트가 Valkey, etcd, MQ 없이 기동하고 HTTP 로 등록하며, Manager 네트워크 안의 worker 가 api 의 gateway 터널을 거쳐 원격을 포함한 Kubernetes 클러스터와 bare-metal 사이트에서 세션 하나를 끝까지 실행 | BAI-1012, BAI-1013 |
| 컴포넌트 사이 인증 | 컴포넌트 토큰 인증이 없음(Python 은 manager ↔ agent 가 ZeroMQ CURVE, manager → Storage Proxy 가 공유 비밀 헤더. `src/ai/backend/agent/config/unified.py` 의 `rpc_auth_manager_public_key`, storage 설정의 공유 비밀) | 컴포넌트가 가입 토큰으로 등록하고 연결이 컴포넌트 토큰으로 인증됨 | BAI-1013 |
| runtime interface 와 Kubernetes 객체 대응 | runtime interface 와 Kubernetes 객체 대응이 없음(`internal/` 은 `doc.go`, `dbtest`, `example` 만) | 같은 sokovan 호출로 두 runtime 의 세션이 실행되고 객체가 정한 대로 만들어짐 | BAI-1013 |
| 상태 모델과 worker 실행 | 요청, 상태, 보고를 나눈 column 과 독립 worker 가 없음(`internal/` 은 `doc.go`, `dbtest`, `example` 만) | 요청, 상태, 보고가 나뉘고 worker 가 Postgres 만으로 깨어나 실행됨 | BAI-1013 |
| API, 상태 변경 조회, SSO 와 TOTP | 같은 DTO 의 GQL 과 REST v2, SSO 로그인을 제공하는 Go 구현이 없음(`api/legacy/` 는 스키마 파일만, `cmd/` 는 `doc.go` 만) | GQL 과 REST v2 를 같은 DTO 로 제공하고, client 가 query 를 polling 해 상태 변경을 받으며, SSO 로그인과 TOTP 가 동작(BEP-1101) | BAI-1012, BAI-1013, BAI-2489 |
| 앱 접근 | Envoy 설정과 ext_authz 경로가 없음(`cmd/` 는 `doc.go` 만) | Kubernetes 는 클러스터마다 Envoy Gateway, bare-metal 은 사이트 Envoy 로 접근 | BAI-1013 |
| 업로드, 다운로드 | Go Storage Proxy 가 없음(`cmd/` 는 `doc.go` 만) | Go Storage Proxy 가 api 가 서명한 파일 토큰으로 업로드와 다운로드를 처리 | BAI-1014 |

## 목표가 아닌 것

- API, worker, 확장 지점, gateway 계약과 등록, entrypoint, 가속기, 앱 접근 세부: BEP-1086~1092
- Storage Proxy 세부: 나중에 추가할 v2 Storage Proxy BEP 에서 다룹니다.
- 브랜치와 전환: BEP-1083 에서 다룹니다.
- Go 코드 구조: BEP-1085 에서 다룹니다.
- Go CLI: 별도 Epic 에서 다룹니다.
- account manager, 이미지 commit, 자동 롤백, 코드 실행(session execute): 첫 릴리스에서 제외합니다.
- Kueue 연동, agent gateway 이중화, 일부 가속기, mTLS 와 사설 CA: 후속으로 다룹니다.

## 설계

### 컴포넌트와 연결

![v2 컴포넌트 구성](BEP-1084/bep-components.ko.svg)

worker 와 Postgres 는 Manager 네트워크 안에만 두고, 실행 환경마다 gateway 하나가 Manager api 로 먼저 WebSocket 터널을 엽니다(TLS 위의 컴포넌트 토큰). worker 는 gateway 로 직접 요청하지 않고 그 터널을 가진 api replica 로 요청하며 replica 가 터널로 전달합니다. 컴포넌트 사이는 HTTP 요청, WebSocket 만 사용하고 worker 의 깨우기는 Postgres 로 하며 MQ, Valkey, etcd 를 두지 않고, gateway 와 Storage Proxy 의 보고는 api 가 받으며 worker 는 외부 요청을 받지 않습니다.

| 컴포넌트 | 역할 |
|---|---|
| WebUI 정적 컨테이너 | `index.html`, 설정, 정적 파일 제공. bare-metal 도 같은 정적 이미지 사용 |
| Manager api | `/api` 아래 동작(GQL, REST v2)과 파일 토큰 서명(BEP-1086), 보고 수신과 gateway 터널 종단, worker 요청 중계(BEP-1089), ext_authz(BEP-1092) |
| Manager worker | sokovan, reconciler, runtime interface(BEP-1087), HTTPRoute 기록(BEP-1092). gateway 와 kube-apiserver 에 직접 연결하지 않고 informer 를 실행하지 않음 |
| gateway, node agent | 실행 환경마다 gateway 하나. bare-metal 사이트는 agent gateway 와 노드마다 node agent, Kubernetes 클러스터는 cluster gateway(클러스터마다 하나, 상태 없음)(BEP-1089, BEP-1079) |
| kernel entrypoint | 커널마다 상주하는 Go 정적 바이너리. 시작 설정, 앱 시작과 중지, 명령 실행(BEP-1090) |
| Storage Proxy | vfolder 디렉터리, quota, 파일 전송(client 와 직접). 세부는 나중에 추가할 v2 Storage Proxy BEP |
| Envoy | 앱 접근. 등록한 Kubernetes 클러스터마다 Envoy Gateway, bare-metal 은 사이트 Envoy(BEP-1092) |

| 연결 | 방식 |
|---|---|
| 환경 → Manager | gateway 가 api 로 먼저 연 WebSocket 터널(연결 row 는 `service_catalog`). bare-metal 은 node agent → agent gateway(WebSocket, 노드가 먼저 연결) → 터널, Kubernetes 는 cluster gateway 가 관리 label 객체의 watch 결과를 같은 터널로 보고 |
| worker → 환경 | worker 가 gateway 연결을 가진 api replica 로 내부 HTTP 요청하면 replica 가 터널로 gateway 에 전달(커널 pull, 생성, 삭제, 목록, 앱 시작과 중지). cluster gateway 는 worker 의 kube API 요청을 중계. Storage Proxy 에는 worker 가 직접 요청 |
| Storage Proxy → Manager | 완료 보고를 Manager api 가 받음 |
| service 찾기 | `service_catalog` 하나, 컴포넌트가 HTTP 로 등록하고 주기적으로 갱신, Manager 클러스터 안의 컴포넌트는 Kubernetes Service DNS 등록. gateway 는 터널 연결 row 가 등록(BEP-1089) |
| 파일 접근 | 업로드, 다운로드, 파일 목록은 client 가 파일 토큰으로 Storage Proxy 에 직접 요청. 모델 정의는 worker 가, task log 는 client 가 읽음 |
| 인증 | 컴포넌트 사이 연결은 TLS 위의 컴포넌트 토큰, 외부 webhook 은 본문 HMAC(BEP-1088). 등록과 신원 확인은 BEP-1089, kernel entrypoint 는 BEP-1090 |
| 지표 | Prometheus 수집, NAT 안쪽 사이트는 사이트 안 Prometheus agent 의 remote_write |

기각한 대안: Callosum, gRPC 같은 별도 RPC. HTTP 계약 하나로 bare-metal 과 Kubernetes 를 맞춥니다.

### runtime interface 와 두 구현

![runtime interface 와 두 구현](BEP-1084/bep-runtime.ko.svg)

sokovan 은 호출하고 커널 보고를 받으며, 그 아래 구현만 자원 그룹의 runtime 종류(`driver`)로 고릅니다. bare-metal 은 sokovan 이 노드를 고르고, Kubernetes 는 sokovan 이 quota, fair share, 승인만 맡고 kube-scheduler 가 노드를 고릅니다. Kubernetes 에서는 노드별 남은 자원으로 들어갈 노드가 있는 경우에만 요청하고 고른 노드는 선호 조건으로만 전달합니다.

| 동작 | bare-metal | Kubernetes |
|---|---|---|
| 이미지 준비 | node agent 가 pull | kubelet 이 pull, 노드에 미리 받지 않고 Node `status.images`(cluster gateway 를 거친 list 로 읽음)는 배치 힌트로만 사용 |
| 커널 생성 | agent gateway 를 거쳐 node agent 가 컨테이너 생성(BEP-1089) | cluster gateway 를 거쳐 아래 객체 생성, 여러 Pod 는 Workload API 로 gang 배치 |
| 커널 삭제, 목록 | agent gateway 를 거쳐 node agent | cluster gateway 를 거쳐 객체 삭제, label 로 목록 |
| 이미지 commit | node agent 가 commit | 첫 릴리스 미지원, capability 로 알림 |
| 보고 | agent gateway 가 터널로 보고하고 api 가 기록(BEP-1089) | cluster gateway 가 관리 label 객체의 watch 결과를 같은 터널로 보고(BEP-1089) |
| 에이전트 id | 설정한 id | `<클러스터 참조>_<노드 이름>` |
| 장치 | node agent 의 가속기 plugin(Go, CDI, BEP-1091) | DRA 와 제조사 driver, 슬롯 → device class 대응. 분할 GPU 는 BEP-1091 의 후속 |

| Backend.AI 단위 | Kubernetes 객체 |
|---|---|
| interactive session | Pod |
| batch session | Job |
| 복제본 그룹 | Deployment + Service, drain 은 readinessGates condition. 종료 방식은 [BEP-1110](BEP-1110-v2-runtime-interface.ko.md) 이 preStop 으로 대체 |
| deployment | HTTPRoute, 그룹 비율은 backendRefs weight |
| 리비전 | 그룹 Deployment 의 ReplicaSet, Pod template annotation 의 리비전 id |

기각한 대안: CRD 와 operator. 기준 상태가 Manager DB 하나이므로 CRD 를 두지 않습니다. cluster gateway 는 상태를 두지 않으므로 이 원칙과 맞습니다.

### 상태와 이벤트

![상태와 이벤트 경로](BEP-1084/bep-events.ko.svg)

기준 상태는 Manager DB 하나이고, 엔티티는 되돌릴 수 있는 자원(domain, project, 사용자, vfolder, image)과 실행(session, deployment)으로 나뉩니다. 요청 안에서 끝나는 전이(soft delete, restore)는 api 가 `state` 를 직접 변경하고, worker 가 처리할 요청(purge, 종료, 중지, 시작)은 api 가 `desired_state` 만 쓰고 worker 가 `state` 를 전이합니다. 두 경우 모두 허용된 전이 함수와 조건부 update 로 변경하고, 실행 환경의 보고는 api 의 보고 수신 경로가 관측 table 에 따로 기록하며, api 는 DB 에만 기록하고 요청에 답할 때 DB 만 읽습니다.

| 항목 | 규칙 |
|---|---|
| `desired_state` | worker 가 처리할 요청의 목표 상태. 엔티티에만 있고 api 가 씀. 소유자 purge 의 하위 엔티티만 worker 가 씀. 처리할 요청이 없는 자원은 NULL. field(kernel, replica group, replica)와 role, role preset, artifact 에는 없음 |
| `state` | 현재 상태. worker 가 요청과 관측을 보고 전이하고, api 는 생성할 때의 첫 값과 요청 안에서 끝나는 전이(soft delete, restore)를 씀 |
| 목표와 속성 | replica 수, 목표 리비전, traffic 은 목표 값 column. bool 은 속성이고 세부 단계는 저장하지 않고 계산(BEP-1087) |
| 관측 | Kubernetes, agent, Storage Proxy 가 보내온 값. 외부 객체 하나에 `runtime_objects` row 하나(외부 객체와 대상의 매핑, 최신 관측 값)를 두고, 관측 상태가 바뀌면 `runtime_observations` 에 쌓음. api 의 보고 수신 경로가 기록(BEP-1087). replica 의 health 는 replica 의 `health_check` 외부 객체의 관측 상태 |
| 재시도 | 시도 횟수와 다음 시도 시각을 저장하고 API 로 내보내지 않음. 저장 위치는 구현에서 정함 |
| 전이 history | 공통 table `transition_history` 에 `desired_state` 와 `state` 가 바뀔 때마다 쌓음: 대상, 이전과 이후 상태, 요청자, 결과와 사유. 관측 상태의 변경은 `runtime_observations` 에 있고 history 조회가 두 table 을 합침(BEP-1086). 현재 상태의 기준은 엔티티 row |
| 삭제 수명 | 자원의 `state`(`ready`, `deleted`, `purging`, history 에만 `purged`)와 purge 요청 `desired_state`(`purged`). soft delete, restore 는 api 가 `state` 를 `ready` ↔ `deleted` 로 변경. `desired_state` 가 `purged` 이면 worker 가 `purging` 으로 전이해 하위와 외부 자원을 정리하고 row 삭제. 실패하면 간격을 늘려 재시도 |

| 항목 | 규칙 |
|---|---|
| 깨우기 | 커밋 후 별도 트랜잭션의 NOTIFY, worker 는 LISTEN 과 주기적 확인 |
| 단일 실행 | `leases` table 의 `term` 으로 lease 마다 worker 하나만 실행. DB 만 쓰는 reconciler 는 전역 lease, 실행 환경을 호출하는 reconciler 는 환경마다 lease(BEP-1087) |
| 클라이언트 상태 변경 | client 가 query 를 polling 하고 api 가 standby 에서 읽음. 서버의 구독과 이벤트 row 없음(BEP-1086) |
| 놓친 보고 | worker 가 gateway 를 거친 커널 목록을 받아 DB 와 비교(BEP-1087) |

기각한 대안: worker 가 처리할 요청도 api 가 `state` 를 직접 전이하는 방식. 요청한 값이 남지 않아 worker 가 실제 상태와의 차이를 읽지 못하고, 같은 전이를 쓰는 쪽이 둘이 됩니다.

### 앱 접근과 인증

![앱 접근 경로](BEP-1084/bep-app-access.ko.svg)

Kubernetes 는 등록한 클러스터마다 Envoy Gateway 와 worker 가 api 의 터널과 cluster gateway 를 거쳐 기록한 HTTPRoute, bare-metal 은 사이트 Envoy 와 agent gateway 가 교체하는 Envoy 설정 파일로 앱에 접근하고, 인증은 둘 다 Manager api 의 ext_authz 가 합니다. SSH, VNC, RDP 는 첫 릴리스에서 CLI 의 HTTP CONNECT 터널을 사용하고 포트 모드도 제공합니다. 로그인 세션, SSO, TOTP 는 webserver 대신 Manager api 가 맡습니다(BEP-1086, BEP-1092).

| 항목 | 원칙 | 세부 |
|---|---|---|
| API 형식 | GQL 과 REST v2 를 같은 DTO 로 제공 | BEP-1086 |
| 자격 증명 | 개인 bearer 토큰과 쿠키 로그인 세션, keypair HMAC 은 받지 않음 | BEP-1086, BEP-1093 |
| SSO, TOTP | Manager api 에 구현, 방식 계약은 BEP-1101, 인증 plugin 은 BEP-1088 | BEP-1086, BEP-1088, BEP-1101 |
| 앱 접근 | Envoy, ext_authz, 포트 모드, CLI 터널, 마지막 접근 | BEP-1092 |
| Envoy 설정 파일 교체 | agent gateway 가 사이트 Envoy 설정 파일을 교체 | BEP-1089 |

기각한 대안: bare-metal 의 Go App Proxy. 새 Go 프록시 서비스를 유지보수해야 합니다(HTTP 엣지 케이스, WebSocket, TCP).

## 영향

- WebUI: GQL subscription 대신 query polling, `/api` 경로, 쿠키 로그인으로 호환이 바뀝니다.
- 설치: bare-metal 은 Docker 28.3 이상, WebUI 정적 이미지, 사이트마다 Envoy 프로세스 하나가 필요합니다.
- Kubernetes: 1.37 이상, 전용 노드 pool 이 필요하고 원격 클러스터도 지원합니다.
- 클러스터에 Envoy Gateway, DRA driver(없으면 device plugin), vfolder 용 storage 가 필요합니다.
- 고객 클러스터에는 chart 하나와 가입 토큰 등록으로 설치합니다(BEP-1089).
- Postgres 운영: LISTEN 용 직접 연결, idle in transaction 시간 제한, 서버마다 연결 pool 상한이 필요합니다.

## 구현 순서

1. API(BAI-1012): 모든 엔티티 API 가 요청을 DB 에 기록하고 상태 변경을 query polling 으로 전달
2. worker 와 runtime(BAI-1013): api 터널 경유 세션 실행, 컴포넌트 토큰, 앱 접근
3. Storage Proxy(BAI-1014): Go Storage Proxy 가 api 가 서명한 파일 토큰으로 업로드와 다운로드를 처리
4. SSO 와 TOTP(BAI-2489): BEP-1101 의 로그인 방식

## 참고

- BEP-1079 VXLAN overlay 클러스터 네트워크, BEP-1083 v2 개발 방식, BEP-1085 v2 Go 코드 구조
- BEP-1086 v2 API(BAI-1015), BEP-1087 v2 worker(BAI-1016), BEP-1088 확장 지점
- BEP-1089 gateway 와 node agent 계약, BEP-1090 kernel entrypoint
- BEP-1091 가속기 plugin, BEP-1092 앱 접근
- 나중에 추가할 v2 Storage Proxy BEP
- Kubernetes Workload API, gang scheduling(1.37 beta)
