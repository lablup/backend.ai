# v2 지표

## 목표

사용자가 자기가 볼 수 있는 세션과 노드의 지표를 PromQL 로 조회하고, auto scaling 과 idle checker 가 같은 조회로 지표와 로그를 읽습니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| PromQL 지표 조회 | 아직 없음(`internal/domain/metricpreset/run.go`) | 사용자가 작성한 PromQL 로 조회하고, session READ 가 있는 세션의 지표만 나옴 | (이슈 미정) |
| 공통 label | 아직 없음(`internal/runtime/`) | bare-metal 과 Kubernetes 의 지표를 같은 label 로 조회 | (이슈 미정) |
| Kubernetes 세션 지표 | 세션별로 모으는 구성이 없음(`internal/runtime/kubernetes/`) | bare-metal 과 같은 지표 이름으로 조회 | (이슈 미정) |
| 추론 엔진 지표 | 모으는 구성이 없음(`internal/runtime/`) | vLLM, SGLang 의 지표를 deployment 로 조회 | (이슈 미정) |
| data source | 아직 없음(`internal/manager/app/app.go`, `internal/worker/app/main.go`) | 지표, 로그 저장소를 data source 로 등록하고 노드마다 선택 | (이슈 미정) |
| 사용자 차트 | 아직 없음(`api/graphql/metric_preset.graphqls`) | 사용자가 PromQL 차트를 저장하고 다른 기기에서 조회 | (이슈 미정) |
| 지표, 로그 기준 auto scaling 과 idle checker | 아직 없음(`migrations/0051_deployments.sql`, `migrations/0019_idle_checkers.sql`) | 규칙이 세션 지표, 노드 지표, 세션 로그, 노드 로그 중 하나를 조회하고, 결과가 없는 조건도 저장 | (이슈 미정) |

## 목표가 아닌 것

- 대시보드의 배치와 panel 의 화면 구성: WebUI 에서 다룹니다.
- 과금과 fair share 의 사용량: 할당한 자원으로 계산하며 지표를 사용하지 않습니다.
- 가속기 plugin 이 값을 읽는 방법: BEP-1091 에서 다룹니다.
- node agent 의 등록과 보고 형식: BEP-1089 에서 다룹니다.
- NVIDIA 가 아닌 가속기의 Kubernetes 지표
- Kubernetes 노드와 agent 의 대응 방식: 후속 BEP. 지금의 대응을 Node label 에 씁니다.
- 여러 data source 에 걸친 PromQL 의 합산: 쿼리 하나는 data source 하나에서 실행합니다.

## 설계

### PromQL 조회와 scope

![PromQL 의 scope 조회](BEP-1097/scope-read.ko.svg)

세션 지표(`session_metric`)와 노드 지표(`agent_metric`)는 session, agent 의 dangling field 이고 권한 타입이 없습니다(BEP-1102). 사용자는 PromQL 을 등록 없이 보내고, 서버는 상위 entity 의 READ 를 확인한 후 PromQL 을 파싱해 모든 series selector 에 scope 의 label 을 추가하고, 다시 직렬화한 쿼리만 저장소에 보냅니다. metric preset 은 기본 차트와 예시 쿼리의 목록이고 RBAC entity 가 아닙니다.

| scope | 세션 지표의 권한 | 노드 지표의 권한 |
|---|---|---|
| session, deployment | 그 session, deployment 의 READ | 조회 안 됨 |
| user, project, domain | scope 전체의 session READ 는 scope label, 일부만 READ 하면 그 session id 목록 | 조회 안 됨 |
| agent, resource group | superadmin, monitor | 그 scope 의 agent READ |
| global | superadmin, monitor | superadmin, monitor |

| 항목 | 규칙 |
|---|---|
| API | `scopedSessionMetric(scope: SessionMetricScope)`, `scopedAgentMetric(scope: AgentMetricScope)`, 지표 이름 목록 `scopedSessionMetricNames`, `scopedAgentMetricNames`, scope 안의 label 값 목록 `scopedSessionMetricLabelValues`, `scopedAgentMetricLabelValues`. 입력은 PromQL, 시각 또는 구간, data source. global 은 `admin` 접두어. REST 는 `POST /v2/session-metrics/scoped/query` 와 같은 모양. label 값 목록: 세션 지표는 `container_metric_name`, `value_type`, 노드 지표는 `gpu`, `UUID`, `modelName`, `device`, `mountpoint`. `backendai_*` 는 없음. 저장소의 label 값 API 에 조회와 같은 조건을 `match[]` 로 넣음. 시작이 없으면 끝에서 1시간 전부터 읽고, 기간은 조회 기간 한도, 개수는 10000개까지 |
| 거절하는 쿼리 | `backendai_*` 에 scope 와 다른 조건, 실험 함수, `label_replace` 와 `label_join` 의 대상이 `backendai_*`(다른 세션의 결과처럼 보임). 400 |
| 추가하는 조건 | series selector 마다 추가. 세션 지표는 agent, resource group, global scope 에만 `backendai_session_id!=""` 를 추가해 노드 series 와 두 번 더하지 않음. 노드 지표는 agent scope 에 agent id, resource group scope 에 resource group id 와 `backendai_agent_id!=""`, global scope 에 `backendai_agent_id!=""` 를 추가하고, 모두 `backendai_session_id=""`, `backendai_project_id=""` 를 추가해 세션과 project 의 series 가 나오지 않음 |
| session id 목록 | 상한은 서버 설정. 넘으면 400. 저장소의 `extra_filters` 로 한 번 더 제한. data source 의 `query_url` 에 `extra_filters`, `extra_filters[]` 가 있으면 더하지 않음(저장소가 여러 개를 합집합으로 읽어 주소의 제한이 약해짐). `query_url` 에 `match[]`, `match` 가 있으면 이름, label 값 목록은 거절(502). query string 이 해석되지 않는 주소는 등록과 설정 때 거절 |
| 비용 한도 | 조회 기간, step, 범위 selector 와 subquery 의 기간, 응답 크기, 사용자의 동시 실행 수. 저장소에 실행 시간, series 수, sample 수 한도 |
| metric preset | 이름, category, 순서, 대상, PromQL, 단위, 기본 차트 표시. superadmin 이 관리하고 인증한 사용자가 목록을 읽음. 노드 CPU, 메모리, 파일시스템, 디스크, 네트워크의 node-exporter preset 을 기본 포함하고, 기본 preset 의 id 는 고정. 기본 차트는 category 의 지표가 수집되는 scope 에만 표시 |
| 사용자 차트(`metric_chart`) | 만든 사용자가 owner 인 field(BEP-1102). 대상 종류, 대상 id(없으면 그 종류 전부), 지표(`session_metric`, `agent_metric`. `agent_metric` 은 agent, resource group 대상만), 이름, PromQL, 단위, 순서 |

기각한 대안: 등록한 metric preset 만 실행(BEP-1050). `sum`, `histogram_quantile` 같은 조합마다 등록이 필요하고, preset 이 RBAC entity 가 되어 데이터의 권한과 preset 의 권한이 겹칩니다.

기각한 대안: scope 자신의 READ 로 판정. 기본 역할 project_member 는 project READ 가 있어, 다른 멤버의 세션 지표를 보게 됩니다.

기각한 대안: resource group scope 의 session READ 로 세션 지표를 조회. project 의 역할이 그 resource group 에도 적용되어, 같은 resource group 을 사용하는 다른 project 의 지표를 보게 됩니다.

기각한 대안: 지표 전용 권한 타입(`session_metric`, `agent_metric` 의 READ). 기본 역할은 session, agent 의 READ 와 지표의 READ 를 늘 같이 부여하고, dangling field 의 판단을 하나로 둡니다.

### 지표의 label

![label 이 붙는 경로](BEP-1097/labels.ko.svg)

세션 지표에는 domain, project, resource group, user, deployment, session, kernel, agent 의 id 를, 노드 지표에는 agent 와 resource group 의 id 를 붙입니다(Kubernetes 는 Node 의 `backend.ai/agent-id`, `backend.ai/resource-group-id` label). label 이름은 `backendai_<종류>_id` 로 고정하고 서버 코드에 둡니다. 값은 커널을 생성할 때 worker 가 정하고, 수집하는 쪽만 붙입니다.

| 항목 | 규칙 |
|---|---|
| 값 | id 만. 바뀔 수 있는 이름은 넣지 않음. deployment 가 없는 세션은 `undefined` |
| 컨테이너가 같은 label 을 내보낸 경우 | 수집 대상에 붙인 값을 사용(`honor_labels: false`). 컨테이너의 값인 `exported_backendai_*` 는 삭제 |
| OTLP 로 받은 지표 | resource 와 datapoint 의 `backendai_*` 를 삭제한 후 Pod label 로 붙임. Pod 대응은 연결의 주소로만 함 |
| 사용자 컨테이너의 `backendai_` 지표 | 수집할 때 제외. 시스템 지표로 속일 수 없음 |
| Kubernetes | Pod label 에 값을 두고 수집할 때 allow list 로 지표의 label 로 옮김. agent 와 노드 지표의 resource group 은 worker 가 환경 동기화 때 Node 에 쓰는 `backend.ai/agent-id`, `backend.ai/resource-group-id` label 에서 읽고, agent 의 자원 그룹이 바뀌면 갱신. worker 는 Node patch 권한을 가짐 |
| Kubernetes 의 복제본 Pod | session, kernel 은 Pod 가 등록된 후 cluster gateway 가 추가. 그 전에는 `undefined` |
| 저장소 접근 | chart 가 저장소에 NetworkPolicy 를 두어 Collector, Manager, vmauth 만 접근. 클러스터 밖의 전송은 vmauth 가 data source 의 인증 secret 으로 확인 |

기각한 대안: 기존 지표에 label 을 추가하지 않고 조회할 때 다른 지표와 join. 원래 지표에 label 이 없어 서버가 조건을 추가할 수 없습니다.

### 수집

![지표의 수집 경로](BEP-1097/collect.ko.svg)

Kubernetes 는 노드마다 하나인 OpenTelemetry Collector 가 kubelet `/metrics/cadvisor`, exporter, 추론 엔진의 지표 주소를 읽고 Pod label 과 Node label 을 붙여 그 노드의 data source 로 보내며(remote write), cAdvisor 값은 `pod`, `namespace` label 을 `groupbyattrs` 로 resource 속성에 옮긴 후 그 두 값으로 `k8sattributes` 가 Pod 를 찾습니다. bare-metal 과 원격 사이트는 Prometheus agent 가 node agent 와 추론 엔진을 읽고, Manager 는 읽을 대상의 목록, label, 보낼 data source 를 service discovery 로 제공합니다. 세션마다 지표용 sidecar 를 두지 않습니다.

| 지표 | bare-metal | Kubernetes |
|---|---|---|
| 세션의 CPU, 메모리, 네트워크, 디스크 IO | node agent | Collector 가 읽은 값을 `backendai_container_utilization{container_metric_name, value_type}` 으로 변환. `container_metric_name` 은 cpu_util, mem, net_rx, net_tx, io_read, io_write, `value_type` 은 current, capacity, pct. `pct` 는 current / capacity x 100 이고 capacity 는 cpu_util 이 1000(core 하나의 millicore), mem 이 메모리 한도. `current` 의 단위는 cpu_util 이 millicore(초당 변화율), mem 이 byte, net_rx, net_tx 가 초당 byte, io_read, io_write 가 누적 byte. net 과 io 는 `capacity`, `pct` 를 내지 않음 |
| 세션의 GPU | node agent | dcgm-exporter 4.8.3 이상을 `--kubernetes`, `--kubernetes-enable-dra` 로 실행하고 service account token mount 와 `resourceslices` 의 get, list, watch 가 필요하며, 이미 있는 것도 같아야 하고 아니면 세션 GPU 지표가 비어 있음. 4.9.0 이상의 지표 이름과 단위도 받음. Collector 는 원래 series 대신 두 series 를 저장소에 보냄. 세션 지표는 `backendai_container_utilization` 의 `cuda_util`(capacity 는 GPU 수 x 100), `cuda_mem`(capacity 는 GPU 메모리). 노드 지표는 GPU 번호, UUID, 모델, agent id, resource group id label 만 남기고 `dra_claim_name`, Pod label 을 포함한 나머지는 삭제. 여러 세션이 나눠 쓰는 GPU 의 노드 series 는 GPU 마다 하나이고, 세션 지표는 그 세션의 몫이 아닌 GPU 전체 값 |
| 추론 엔진(vLLM, SGLang) | deployment 의 지표 주소(포트, 경로) | 같음 |
| 노드 | node agent 의 장치 지표, node-exporter | node-exporter, dcgm-exporter |
| 로그에서 만든 지표 | 해당 없음 | Collector 의 count connector 가 조건과 속성별 줄 수를 지표로 보냄 |
| 기본 항목 | kernel 마다 CPU, 메모리, 네트워크, 디스크 입출력. GPU 마다 사용률, 메모리 | 같음. 그 밖은 설정으로 추가. 디스크 IO 는 블록 장치의 입출력만 세므로 tmpfs, 네트워크 파일시스템, page cache 로 처리한 것은 빠지고, 블록 입출력이 없으면 비어 있음 |

| 구성 요소 | 설치 | 없을 때 |
|---|---|---|
| Collector, dcgm-exporter | chart 에 포함하고 끌 수 있음. GPU Operator 의 것처럼 이미 있는 dcgm-exporter 사용 가능. Collector 의 권한은 `nodes/metrics`, pods 와 nodes 의 watch, chart 로 설치하는 dcgm-exporter 의 권한은 pods 와 `resourceslices` 의 get, list, watch | 해당 지표의 결과가 비어 있음 |
| node-exporter | 선택. 이미 있는 것을 사용 가능 | 노드의 OS 지표가 비어 있음 |
| 노드별 data source | Manager 가 노드 이름별 exporter 를 담은 Collector 설정을 생성 | 기본 data source 로 보냄 |
| 추론 엔진의 metric preset | 엔진별 category 로 기본 포함(요청 수, KV cache 사용률, 첫 token 지연, 초당 token) | 사용자가 PromQL 로 조회 |
| recording rule | 긴 기간 그래프용 scope 합계, 무거운 percentile. scope 의 label 을 유지. 세션별 label 이 없는 합계는 agent, resource group, global scope 의 세션 지표 조회에 나오지 않음 | 원래 series 로 계산 |
| 제외하는 series | Backend.AI 가 만들지 않은 Pod 의 series, container id 와 image 같은 label | 해당 없음 |
| 로컬 k8s 스택 | `scripts/k8s-local-stack.sh` 의 선택 변수로 kind 에 VictoriaMetrics, Collector, node-exporter 를 띄우고 저장소를 기본 지표 data source 로 등록 | 지표 결과가 비어 있음 |

기각한 대안: 세션마다 sidecar. 노드에서 하나가 모든 컨테이너를 읽을 수 있고, sidecar 는 세션마다 자원을 사용하며 GPU 를 읽을 장치 권한이 더 필요합니다.

### data source 와 저장소

![지표를 사용하는 기능](BEP-1097/consumers.ko.svg)

지표와 로그의 저장소는 data source 로 Manager DB 에 등록하고, 저장소 종류(`kind`)는 그 이름의 plugin 이 조회와 설정 검증을 맡습니다. 노드마다 보낼 data source 를 선택할 수 있고, 지표 쿼리 하나는 data source 하나에서 실행합니다. 지표 plugin 은 Prometheus 조회 API 하나이고, 기본 저장소는 VictoriaMetrics 와 VictoriaLogs 입니다(Apache 2.0).

| 항목 | 규칙 |
|---|---|
| data source | 이름, signal(`metric`, `log`), `kind`, `config`(조회 주소, 전송 주소, secret 참조), signal 마다 기본 하나. superadmin 이 관리하고 인증한 사용자가 이름을 읽음 |
| 노드 대응 | 노드와 signal 마다 data source 하나. session, deployment, agent scope 의 지표 쿼리는 그 노드들의 data source 에서 실행하고, 둘 이상이면 400. 로그 조회와 줄 수는 data source 별 결과를 합침(BEP-1103). 그 밖의 scope 는 입력의 data source, 없으면 기본 data source |
| plugin | 설정 검증, 조회, 상태 확인, Collector 의 exporter 설정. 외부 시스템의 공개 프로토콜로 구현하고 그 server module 과 코드를 가져오지 않음 |
| 서버 설정 | Manager 와 worker 의 `-metric-store-url` 은 기본 data source 가 없을 때 처음 만드는 값. 그 후에는 읽지 않음 |
| 로컬 설치 | VictoriaMetrics, VictoriaLogs 단일 노드 |
| staging, 운영 | 항상 HA. VictoriaMetrics cluster(replication factor 2, vmstorage 3), vmauth 두 대. VictoriaLogs 두 대에 Collector 가 함께 보내고, 조회는 한 대를 사용하다 장애 시 다른 대로 전환 |
| 이관 | preset 의 `${{labels}}` 는 빈 값, `${{window}}` 는 `time_window`(비면 서버 기본값), `${{group_by}}` 는 `group_labels` 로 변환. auto scaling 규칙과 utilization idle checker 는 source `session_metric` 과 preset 의 PromQL 로 이관. preset 의 권한 row, entity label, GraphQL Node 는 삭제 |

| 기능 | 조회 | 저장소나 결과가 없을 때 |
|---|---|---|
| 지표 조회, 사용률 화면 | 한 시점 또는 구간 | 저장소가 없으면 503, 저장소 실패는 502, 결과가 없으면 빈 목록 |
| auto scaling | 규칙의 source(`session_metric`, `agent_metric`, `session_log`, `agent_log`)와 조건을 deployment 와 그 replica 의 agent 로 한 시점 조회. 지표는 PromQL 의 값 하나, 로그는 구간 안의 줄 수(조건은 BEP-1103 의 조회 조건). 임계값, step, cooldown, replica 범위는 지금 규칙의 칸. 최근 값, 판정 시각, 상태(`ok`, `no_data`, `multiple_values`, `query_failed`)를 기록 | 판정하지 않음. replica 수를 유지 |
| idle checker | 같은 source 와 조건을 session 과 그 kernel 의 agent 로 조회. 로그는 구간 안의 줄 수가 0 이면 idle | 판정하지 않음. 세션을 종료하지 않음 |
| 규칙의 권한 | 규칙을 생성, 수정할 때와 판정할 때마다 만든 사용자의 그 source 조회 권한을 확인(노드 로그는 superadmin, monitor). 판정 때 권한이 없으면 `query_failed`. 최근 값은 그 source 의 조회 권한이 있는 사용자에게만 반환 | 해당 없음 |

기각한 대안: 저장소 주소를 서버 설정에만 둠. 주소를 변경할 때마다 Manager api 와 worker 를 다시 배포하고, 노드마다 다른 저장소를 둘 수 없습니다.

기각한 대안: AGPL 저장소(Loki, Mimir)를 기본으로 둠. 함께 배포하면 고객의 라이선스 정책에 걸릴 수 있고, 같은 기능의 Apache 2.0 저장소가 있습니다.

기각한 대안: scope 안 노드들의 data source 결과를 합침. `sum`, `topk`, `histogram_quantile` 이 저장소마다 따로 계산되어 틀린 값이 나옵니다.

## 영향

- API: metric preset 실행 API 가 PromQL 조회 API 로 대체되고, metric preset 은 목록만 남습니다.
- auto scaling, idle checker: `metric_preset_id` 대신 source 와 조건을 가집니다.
- 권한: 지표 권한 타입과 metric preset 의 RBAC entity 가 없어집니다(BEP-1102).
- 수집: `nodes/metrics`, pods, nodes watch, Node patch, deployment revision 의 지표 주소
- 운영자: data source 를 등록해야 지표를 조회하고, 이전 label 의 dashboard 를 수정합니다.
- 운영자: staging 과 운영은 HA 저장소를 설치하고, 저장소에 비용 한도를 설정합니다.
- WebUI: 지표 화면이 PromQL 조회 API, 사용자 차트, data source 이름을 사용합니다.

## 구현 순서

1. data source: 저장소 등록과 노드별 선택, Prometheus 조회 plugin 으로 data source 목표를 해소
2. PromQL 조회: scope 의 label 추가와 거절 규칙으로 PromQL 지표 조회 목표를 해소
3. metric preset 과 사용자 차트: preset 목록 전환, 이관, 차트 저장으로 사용자 차트 목표를 해소
4. auto scaling 과 idle checker: source 별 규칙, 관측 상태, 이관으로 해당 목표를 해소
5. bare-metal 수집: node agent 의 label, service discovery 로 공통 label 목표를 해소
6. Kubernetes: Node label, Collector, 추론 엔진 지표, chart, 로컬 스택으로 세션, 추론 지표 목표를 해소

## 참고

- [BEP-1050](BEP-1050-prometheus-query-preset-system.ko.md): 이 BEP 가 preset 실행을 대체
- [BEP-1056](BEP-1056-scope-linked-metric-catalog.ko.md): 이 BEP 로 대체됨
- [BEP-1084](BEP-1084-v2-architecture.ko.md): 컴포넌트 구성과 지표의 전송
- [BEP-1086 aggregate](BEP-1086/aggregate.ko.md): scope 별 집계의 권한
- [BEP-1089](BEP-1089-v2-agent-contract.ko.md): node agent 의 등록과 보고
- [BEP-1091](BEP-1091-v2-accelerator-plugins.ko.md): 가속기 plugin
- [BEP-1099](BEP-1099-v2-kubernetes-runtime.ko.md): kernel Pod 의 label
- [BEP-1102](BEP-1102-v2-permission-model.ko.md): dangling field 의 판단
- [BEP-1103](BEP-1103-v2-logs.ko.md): 로그의 수집과 scope 조회
