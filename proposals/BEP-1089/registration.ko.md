<!-- context-for-ai
type: detail-doc
parent: BEP-1089 (v2 Gateway 와 Node Agent 계약)
scope: 컴포넌트 사이 인증 경로, 가입 토큰과 컴포넌트 토큰, 신원 확인, Kubernetes 클러스터 설치
depends-on: [requests.ko.md, webhook.ko.md]
-->

# BEP-1089: 등록과 인증

## 설계

### 인증 경로와 신원 확인

![컴포넌트 사이 인증 경로](auth-paths.ko.svg)

첫 릴리스의 컴포넌트 사이 연결은 TLS(서버 인증서만) 위에서 컴포넌트 토큰으로 인증합니다. 중간에 TLS 를 끝내는 L7 로드밸런서는 두지 않고 L4 TCP passthrough 를 사용합니다.

| 경로 | 인증 |
|---|---|
| gateway → api 의 터널 연결과 터널로 오는 보고, Prometheus 와 Prometheus agent → api 의 지표 수집 대상 목록(BEP-1097) | 컴포넌트 토큰 |
| worker → api(터널 요청 중계) | Manager 네트워크 안의 내부 HTTP |
| worker → Storage Proxy, Storage Proxy → api 의 보고 | 컴포넌트 토큰(세부는 나중에 추가할 v2 Storage Proxy BEP) |
| Envoy → api 의 ext_authz | 컴포넌트 토큰을 요청 헤더로 보냄 |
| node agent → agent gateway | 컴포넌트 토큰, node agent 가 먼저 연결한 연결. agent gateway 가 터널로 api 에 토큰 확인을 요청 |
| 외부 webhook | 본문 HMAC(BEP-1088) |
| kernel entrypoint | BEP-1090 |

| 신원 | 규칙 |
|---|---|
| 컴포넌트 id | 컴포넌트 토큰의 row id 를 Manager DB 의 등록 row(어느 사이트, 클러스터의 어느 gateway, node agent)와 맞춤 |
| 보고 확인 | api 는 보고한 gateway 가 그 노드, 클러스터를 맡는지 확인 |
| 폐기 | 등록 row 삭제 |
| 사이트 Envoy | agent gateway 가 터널로 Envoy 용 컴포넌트 토큰을 따로 발급받아 Envoy 설정에 넣음 |
| 클러스터의 Envoy Gateway | cluster gateway 가 터널로 Envoy 용 컴포넌트 토큰을 따로 발급받아 Envoy Gateway 의 ext_authz 설정에 넣음 |
| Storage Proxy | 나중에 추가할 v2 Storage Proxy BEP 에서 다룸 |

### 가입 토큰과 컴포넌트 토큰

![가입 토큰과 컴포넌트 토큰 발급](join.ko.svg)

가입 토큰으로 첫 연결을 하면 컴포넌트가 토큰의 지문으로 api 서버를 확인하고(kubeadm, k3s, Teleport 와 같은 방식), api 가 등록 row 를 만들어 컴포넌트 토큰을 발급합니다. 이후 연결은 TLS 위에서 컴포넌트 토큰으로 인증합니다. 사설 CA 는 두지 않습니다.

| 항목 | 규칙 |
|---|---|
| 가입 토큰 | 짧은 수명, 등록 수 제한, api 서버 인증서 지문 포함 |
| 첫 연결 | 토큰의 지문으로 api 서버 확인 후 등록 요청, api 가 등록 row 생성 |
| 컴포넌트 토큰 | `<row id>.<비밀 부분>`, DB 에는 hash |
| node agent 등록 | 사이트 가입 토큰으로 agent gateway 에 연결하면 agent gateway 가 터널로 api 에 등록을 요청하고, api 가 node 등록 row 와 컴포넌트 토큰을 발급 |
| 후속 | mTLS 와 사설 CA(root 와 중간 CA, 중간 CA 키는 api 가 아닌 내부 쪽이나 KMS 에 보관, 고객 PKI), 라이센스 서버와 맞추는 방안(설치마다 신원, 중간 CA 서명). 등록 row 위에서 자격 증명만 변경 |

### Kubernetes 클러스터 설치

![Kubernetes 클러스터 설치](cluster-install.ko.svg)

고객 클러스터에는 chart 하나(namespace, ServiceAccount, namespace 범위 RBAC, cluster gateway)를 설치하고 가입 토큰을 등록합니다. 클러스터 자격 증명은 클러스터 안 ServiceAccount 로만 두고, Manager 가 실행되는 클러스터도 같은 방식으로 등록합니다. 원격 클러스터를 첫 릴리스부터 지원하며 앱 접근은 등록한 클러스터마다 Envoy Gateway 를 둡니다(BEP-1092).

| 구분 | 내용 |
|---|---|
| chart 가 설치 | namespace, ServiceAccount, namespace 범위 RBAC, cluster gateway. 지표의 Collector 를 켠 경우 클러스터 범위의 `nodes/metrics` 읽기와 pods, nodes 의 watch 권한(BEP-1097) |
| 등록 | 가입 토큰 등록 |
| 미리 있어야 함 | Envoy Gateway, DRA driver(없으면 device plugin), vfolder 용 storage |
