# v2 지표

## 목표

사용자가 자기가 볼 수 있는 세션과 노드의 지표를 scope 로 조회하고, auto scaling 과 idle checker 가 같은 지표를 읽습니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| scope 별 지표 조회 | preset 실행은 superadmin, monitor 만 가능(main 의 `services/prometheus_query_preset/processors.py`) | 세션 지표의 READ 가 있는 project 의 지표만 조회됨 | (이슈 미정) |
| 공통 label | 컨테이너와 모델 서비스의 label 이름이 다름(main 의 `agent/metrics/metric.py`) | 두 지표를 같은 label 로 조회 | (이슈 미정) |
| Kubernetes 세션 지표 | 세션별로 모으는 구성이 없음(`internal/`) | bare-metal 과 같은 지표 이름으로 조회 | (이슈 미정) |
| 지표 기준 auto scaling | 기준이 세 종류이고 둘은 Valkey 를 읽음(`migrations/0001_initial_schema.sql` 의 `metric_source`) | metric preset 하나를 deployment id 로 조회 | (이슈 미정) |

## 목표가 아닌 것

- 대시보드와 panel 의 저장, 화면 구성
- 과금과 fair share 의 사용량: 할당한 자원으로 계산하며 지표를 쓰지 않습니다.
- 가속기 plugin 이 값을 읽는 방법: BEP-1091 에서 다룹니다.
- node agent 의 등록과 보고 형식: BEP-1089 에서 다룹니다.
- 지표 저장소의 장기 보존, 이중화, remote write 의 인증 구성
- NVIDIA 가 아닌 가속기의 Kubernetes 지표

## 설계

### metric preset 과 scope 조회

![metric preset 의 scope 조회](BEP-1097/scope-read.ko.svg)

metric preset 은 관리자가 저장하는 PromQL template 이고, 지표의 대상(`target_type`)이 세션(`session`)인지 노드(`agent`)인지를 가집니다. 권한 종류 `session_metric`, `agent_metric` 을 추가하고 READ 만 둡니다. 서버는 scope 에서 이 READ 를 확인한 후 PromQL 을 파싱해 모든 series 조건에 그 scope 의 label 을 추가하고, 파싱하지 못하면 실행하지 않습니다.

| scope | 세션 지표의 권한 | 노드 지표의 권한 |
|---|---|---|
| session, deployment | 그 session, deployment 의 READ | 조회 안 됨 |
| user, project, domain | 그 scope 의 `session_metric` READ | 조회 안 됨 |
| agent, resource group | 전역 `session_metric` READ | 그 scope 의 `agent_metric` READ |
| global | 전역 `session_metric` READ | 전역 `agent_metric` READ |
| 기본 역할 | 사용자 본인, project 관리자, domain 관리자 | 왼쪽과 project 멤버 |

| 항목 | 규칙 |
|---|---|
| 이름 | main 의 Prometheus query preset 을 대체. 저장소 종류를 이름에 넣지 않음 |
| 대상이 없는 preset | global 조회만 가능. label 이 없는 지표(PostgreSQL 등)에 사용 |
| template 의 변수 | `${{labels}}`, `${{window}}`, `${{group_by}}`. 값을 채운 후 파싱. 한 시점과 구간 조회가 같은 template 을 씀 |
| 이미 있는 조건 | 유지하고 조건을 추가. 다른 scope 의 id 를 적어도 빈 결과 |
| 노드 지표, 대상이 없는 preset | 모든 series 조건에 `backendai_session_id=""` 을 추가. 사용자 컨테이너가 같은 이름으로 내보낸 지표와 세션 지표가 나오지 않음 |
| 공유받은 세션 | 세션 id 로 조회. user, project 의 조회에는 원래 소유자의 것만 포함 |

기각한 대안: scope 자신의 READ 로 판정. 기본 역할 project_member 는 project READ 가 있어, 다른 멤버의 세션 지표를 보게 됩니다.

기각한 대안: resource group scope 의 `session_metric` READ 로 세션 지표를 조회. project 와 resource group 을 연결하면 project 의 역할이 그 resource group 에도 적용되어, 같은 resource group 을 쓰는 다른 project 의 지표를 보게 됩니다.

기각한 대안: 세션 지표를 session READ 로 판정. 세션 목록의 권한과 지표의 권한을 따로 부여할 수 없습니다.

기각한 대안: scope 종류와 지표를 잇는 table(BEP-1056). 조회할 수 있는 scope 는 지표의 대상이 정하므로 따로 저장할 값이 없습니다.

### 지표의 label

![label 이 붙는 경로](BEP-1097/labels.ko.svg)

세션 지표에는 domain, project, resource group, user, deployment, session, kernel, agent 의 id 를, 노드 지표에는 agent 와 resource group 의 id 를 붙입니다. label 이름은 `backendai_<종류>_id` 로 고정하고 서버 코드에 둡니다. 값은 커널을 생성할 때 worker 가 정합니다.

| 항목 | 규칙 |
|---|---|
| 값 | id 만. 바뀔 수 있는 이름은 넣지 않음 |
| deployment 가 없는 세션 | `undefined` |
| 컨테이너가 같은 label 을 내보낸 경우 | 수집 대상에 붙인 값을 씀(`honor_labels: false`) |
| 사용자 컨테이너의 `backendai_` 지표 | 수집할 때 버림. 시스템 지표로 속일 수 없음 |
| Kubernetes | Pod label 에 값을 두고 수집할 때 지표의 label 로 옮김. agent 는 Node label 에서 읽음 |
| Kubernetes 의 복제본 Pod | session, kernel 은 Pod 가 등록된 후 cluster gateway 가 추가. 그 전에는 `undefined` |

기각한 대안: 기존 지표에 label 을 추가하지 않고 조회할 때 다른 지표와 join. 원래 지표에 label 이 없어 서버가 조건을 추가할 수 없습니다.

### 수집

![지표의 수집 경로](BEP-1097/collect.ko.svg)

Prometheus 가 대상을 주기적으로 읽고, Manager 는 읽을 대상의 목록과 label 만 service discovery 로 제공합니다. NAT 안쪽 사이트와 원격 클러스터에는 Prometheus agent 를 한 벌씩 두어 중앙 저장소로 보냅니다(remote write). 세션마다 지표용 sidecar 를 두지 않습니다.

| 지표 | bare-metal | Kubernetes |
|---|---|---|
| 세션의 CPU, 메모리 | node agent | 노드마다 하나인 OpenTelemetry Collector 가 kubelet 에서 읽음 |
| 세션의 GPU | node agent | dcgm-exporter 의 Pod 별 값을 세션 지표로 변환 |
| 모델 서비스 | 앱의 지표 주소를 직접 읽음 | 같음 |
| 노드 | node agent 의 장치 지표, node-exporter | node-exporter, dcgm-exporter |

| 구성 요소 | 설치 | 없을 때 |
|---|---|---|
| node agent 의 지표 | 제품에 포함 | 해당 없음 |
| Collector, dcgm-exporter | chart 에 포함하고 끌 수 있음. 이미 있는 dcgm-exporter 사용 가능 | 해당 지표의 결과가 비어 있음 |
| node-exporter | 선택 | 노드의 OS 지표가 비어 있음 |

기각한 대안: 세션마다 sidecar. 노드에서 하나가 모든 컨테이너를 읽을 수 있고, sidecar 는 세션마다 자원을 쓰며 GPU 를 읽을 장치 권한이 더 필요합니다.

### 저장소와 지표를 쓰는 기능

![지표를 쓰는 기능](BEP-1097/consumers.ko.svg)

지표는 Prometheus 조회 API(`/api/v1/query`, `/api/v1/query_range`)를 제공하는 저장소에만 있고 Manager DB 에 저장하지 않습니다. 설치할 때 저장소를 함께 설치하는 것이 기본이고, 이미 있는 저장소는 주소로 설정합니다. 저장소가 없어도 세션과 배포는 동작합니다.

| 기능 | 조회 | 저장소나 결과가 없을 때 |
|---|---|---|
| 지표 조회, 사용률 화면 | 한 시점 또는 구간 | 저장소가 없으면 오류, 결과가 없으면 빈 목록 |
| auto scaling | 규칙의 metric preset(세션 대상만)을 deployment id 로 한 시점 조회하고 첫 값을 사용 | 판정하지 않음. replica 수를 유지 |
| 사용률 기준 idle checker | metric preset(세션 대상만)을 session id 로 한 시점 조회 | 판정하지 않음. 세션을 종료하지 않음 |

기각한 대안: 현재 사용률을 Valkey 에도 저장(main). v2 는 Valkey 를 두지 않고(BEP-1084), 같은 값을 두 곳에서 관리하게 됩니다.

## 영향

- API: `prometheus-query-presets` 가 `metric-presets` 로 바뀝니다.
- auto scaling: `KERNEL`, `INFERENCE_FRAMEWORK` 기준과 지표 이름 입력이 없어집니다.
- 이관: `KERNEL` 의 CPU, 메모리, GPU 규칙은 기본 preset 으로 변경하고 임계값을 유지합니다.
- 이관: preset 을 쓰던 `PROMETHEUS` 규칙은 그대로 옮기고, 나머지 규칙은 deployment 와 지표 이름만 로그에 남깁니다.
- 이관: 기존 preset 의 대상은 허용 label 로 정하고, 정하지 못하면 비워 둡니다.
- 운영자: 저장소가 없으면 현재 사용률도 볼 수 없습니다. 이전 label 이름을 쓰는 dashboard 를 수정해야 합니다.
- 권한: Collector 가 클러스터 범위의 `nodes/stats` 읽기 권한을 요구합니다.

## 구현 순서

1. metric preset 이관: 새 이름의 API 와 table, 지표의 대상
2. scope 조회: 권한 확인과 label 추가, auto scaling 의 조회
3. bare-metal 수집: node agent 의 label, service discovery 와 그 인증
4. Kubernetes 수집: Collector, GPU 지표의 변환, chart

## 참고

- [BEP-1050](BEP-1050-prometheus-query-preset-system.ko.md): 이 BEP 로 대체됨
- [BEP-1056](BEP-1056-scope-linked-metric-catalog.ko.md): 이 BEP 로 대체됨
- [BEP-1084](BEP-1084-v2-architecture.ko.md): 컴포넌트 구성과 지표의 전송
- [BEP-1086 aggregate](BEP-1086/aggregate.ko.md): scope 별 집계의 권한
- [BEP-1089](BEP-1089-v2-agent-contract.ko.md): node agent 의 등록과 보고
- [BEP-1091](BEP-1091-v2-accelerator-plugins.ko.md): 가속기 plugin
