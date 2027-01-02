# v2 세션과 노드의 로그

## 목표

사용자가 자기가 볼 수 있는 세션과 노드의 로그를 scope 로 조회하고, 세션이 끝난 뒤에도 로그 저장소에서 읽습니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 세션 로그 조회 | 아직 없음(`api/graphql/session.graphqls`) | 끝난 세션의 로그를 session id 로 조회 | BAI-2535 |
| scope 별 로그 조회 | 아직 없음(`api/graphql/`) | project scope 조회에 session READ 가 있는 세션의 로그만 나옴 | (이슈 미정) |
| 노드 로그 조회 | 아직 없음(`api/graphql/`) | superadmin, monitor 가 agent scope 로 그 노드의 로그를 조회 | (이슈 미정) |
| 로그 data source | 아직 없음(`internal/manager/app/app.go` 에 지표 저장소 주소만) | VictoriaLogs 를 log data source 로 등록하고 조회 | (이슈 미정) |
| Kubernetes 로그 수집 | 아직 없음(`internal/runtime/kubernetes/kernels.go` 의 `TerminateKernel`) | 스스로 끝난 kernel 의 마지막 출력이 저장소에 남음 | (이슈 미정) |

## 목표가 아닌 것

- 서버 구성 요소(manager, worker, api)의 로그 조회 API: 운영 도구에서 봅니다.
- bare-metal 노드의 로그 수집: 이후 BEP 에서 다룹니다.
- Kubernetes 노드와 agent 의 대응 방식: 후속 BEP. 지금의 대응을 Node label 에 씁니다.
- main 의 background task 로그(`/_/logs`)
- 로그 기반 알림과 화면 구성
- 로그 저장소의 보관 기간 값: 저장소의 운영 문서에서 다룹니다.
- Loki 등 다른 저장소의 plugin: 고객 설치에 그 저장소가 있을 때 추가합니다.

## 설계

### 로그 field 와 scope 조회

![로그의 scope 조회](BEP-1103/scope-read.ko.svg)

세션 로그(`session_log`)와 노드 로그(`agent_log`)는 session, agent 의 dangling field 이고 권한 타입이 없습니다(BEP-1102). 서버는 scope 에서 상위 entity 의 READ 를 확인한 후 그 scope 의 label 조건을 저장소 조회에 항상 전달합니다. 조회 조건은 저장소의 쿼리 언어가 아니라 서버가 정한 형식이고, data source 의 plugin 이 자기 쿼리로 변환합니다.

| scope | 세션 로그 | 노드 로그 |
|---|---|---|
| session, deployment | 그 session, deployment 의 READ | 조회 안 됨 |
| user, project, domain | scope 전체의 session READ 는 scope label, 일부만 READ 하면 그 session id 목록 | 조회 안 됨 |
| agent, resource group | superadmin, monitor | superadmin, monitor. 다른 project 의 Pod 이름과 image 가 포함됨 |
| global | superadmin, monitor | superadmin, monitor |

| 항목 | 규칙 |
|---|---|
| API | GraphQL `scopedSessionLogConnection(scope: SessionLogScope)`, `scopedAgentLogConnection(scope: AgentLogScope)`, global 은 `admin` 접두어. REST `POST /v2/session-logs/scoped/search/cursor`, agent 도 같은 모양 |
| 조건 | 기간, kernel, stream(stdout, stderr), 포함 문자열. session 조회의 기본은 main kernel 과 세션의 생성부터 끝까지 |
| 결과 | 시각, session, kernel, stream, 본문의 줄 목록. 시각 순 |
| 커서 | 저장소마다 읽은 위치(시각과 같은 시각 안의 순번). 같은 조건으로만 이어 읽고, 실행 중 세션도 커서로 이어 읽음(follow 없음). 현재 시각에서 수집 지연(서버 설정)보다 이전의 줄만 반환. 조회 인스턴스가 바뀌면 커서를 거절(409)하고 클라이언트가 다시 조회 |
| scope 조건 | plugin 이 사용자 조건과 별도로 전달(VictoriaLogs 는 `extra_stream_filters`). 포함 문자열은 substring filter 로 escape 해 본문 어디에서든 대소문자를 구분해 일치 |
| 줄 수 조회 | 같은 조건의 구간 안 줄 수. plugin 이 저장소의 집계로 변환(VictoriaLogs 는 `stats count()`). 비용 한도는 지표 조회와 같음. auto scaling, idle checker 가 사용 |
| 공유받은 세션 | session id 로 조회. user, project 조회에는 원래 소유자의 것만 포함 |

기각한 대안: 저장소의 쿼리 언어(LogsQL, LogQL)를 사용자에게 엶. 저장소마다 언어가 다르고, 하위 쿼리와 join 안까지 scope 조건이 들어가는지 서버가 보장할 수 없습니다. 로그의 집계는 로그에서 만든 지표(BEP-1097)로 조회합니다.

기각한 대안: 로그 전용 권한 타입(`session_log` READ). 세션을 볼 수 있는 사용자에게서 그 로그만 따로 차단할 필요가 없고, dangling field 의 판단을 하나로 둡니다.

### 로그 data source

![로그 data source 와 조회 경로](BEP-1103/stores.ko.svg)

로그 저장소는 BEP-1097 의 data source(signal `log`)이고, 노드마다 data source 를 선택하지만 세션이 실행될 때의 노드의 data source 는 저장하지 않으므로, 조회는 등록된 로그 data source 를 모두 조회해 결과를 시각 순으로 합칩니다. 첫 plugin 은 `victorialogs` 이고, 다른 저장소는 같은 조회 계약의 plugin 을 추가합니다. data source 가 없는 설치는 BEP-1099 의 커널 로그 요청으로 실행 중 kernel 의 로그만 받습니다.

| 항목 | 규칙 |
|---|---|
| 첫 plugin | `victorialogs`. Collector 는 OTLP 로 보내고, 조회는 LogsQL 로 변환 |
| 원격 사이트, 원격 클러스터 | 사이트의 Collector 가 그 노드의 data source 로 보냄 |
| data source 가 없을 때 | session scope 만 조회. api 가 요청 row 를 기록하고 lease 를 가진 worker 가 `pods/log` 로 받을 때까지 정한 시간 대기(BEP-1099). 다른 scope 는 503. 응답은 data source 가 있을 때와 같은 모양이고, stream 과 커서는 없음 값이며 시각은 `pods/log` 의 `timestamps` 로 채움. 기간과 포함 문자열 조건은 저장한 출력에 적용하고, stream 조건은 400(invalid input) |
| 저장소 오류 | 저장소 미설정과 저장소 실패를 지표 조회와 같은 오류(503, 502)로 구분 |
| 이전 로그 | 조회하는 kernel 에 이관한 `kernels.container_log` 가 있는 session 조회는 저장소를 조회하지 않고 저장된 출력을 반환. 줄의 시각과 stream 은 없음 값이고, 기간 조건은 적용하지 않고, stream 조건은 400(invalid input) |

기각한 대안: resource group 마다 저장소를 지정. 로그를 보내는 단위는 노드의 Collector 이고, 노드가 resource group 을 옮기면 같은 노드의 로그가 두 저장소로 나뉩니다.

기각한 대안: 저장소가 있어도 실행 중 세션은 Kubernetes API 로 조회. 한 세션의 로그가 두 경로로 나뉘어 경계에서 빠지거나 겹칩니다.

### Kubernetes 수집

![노드의 로그 수집](BEP-1103/collect.ko.svg)

지표를 모으는 노드의 OpenTelemetry Collector(BEP-1097)가 로그 pipeline 을 따로 두고 로그 저장소로 보냅니다. label 은 지표와 같은 `backendai_<종류>_id` 이고, Collector 가 Pod label 에서, agent id 는 BEP-1097 의 Node label `backend.ai/agent-id` 에서 붙여 저장소의 stream field 로 둡니다. 스스로 끝난 kernel 의 Job 과 Pod 는 유예 시간이 지나서 삭제하고, 종료 요청을 받은 kernel 은 바로 삭제하며 Collector 가 그때까지 읽은 줄을 보냅니다.

| 항목 | 규칙 |
|---|---|
| 대상 | 세션 로그는 kernel Pod 의 stdout, stderr. 노드 로그는 kubelet 과 container runtime. 그 밖의 Pod 는 제외 |
| stream field | `backendai_*` id 전부. kernel 마다 stream 하나 |
| 본문 | 앱이 정하는 것은 본문뿐. 본문을 parse 해 `backendai_*` field 로 올리지 않음 |
| 읽은 위치 | Collector 가 노드에 저장해 재시작 후 이어 읽음 |
| 양 제한 | Collector 의 메모리 한도와 저장소의 수신 한도. 넘친 줄은 삭제하고 Collector 지표에 남김 |
| 삭제 유예 | `release_kernels` 의 Job, Pod 삭제에 기본 60초. 저장소가 없으면 0 |
| 지표와의 분리 | pipeline 과 보내기 queue 를 따로 둠. 로그가 몰려도 지표 전송이 밀리지 않음 |

기각한 대안: 세션마다 로그 sidecar. 노드에서 하나가 모든 container 의 로그 파일을 읽을 수 있고, sidecar 는 세션마다 자원을 사용합니다.

기각한 대안: 로그만 모으는 수집기(Fluent Bit 등)를 따로 둠. 노드마다 DaemonSet 이 하나 늘고 label 규칙을 두 곳에서 관리합니다.

## 영향

- 권한: Collector 가 노드의 `/var/log/pods` 와 journal 을 읽습니다.
- API: 로그 조회 API 가 추가되고, main 의 `GET /session/{name}/logs` 를 대체합니다.
- WebUI: 세션 로그 화면이 새 조회 API 와 커서를 사용합니다.
- auto scaling, idle checker: 로그 조건의 줄 수로 판정할 수 있습니다(BEP-1097).
- 운영자: log data source 를 등록해야 끝난 세션의 로그가 남고, staging 과 운영은 HA 로 설치합니다.
- 자원: 스스로 끝난 kernel 의 Pod 가 유예 시간 동안 남습니다. 자원 할당은 kernel 종료 때 반환합니다.

## 구현 순서

1. 로그 data source: `victorialogs` plugin 과 저장소가 없을 때의 요청으로 로그 data source 목표를 해소
2. scope 조회: dangling field 선언, 권한 확인, label 조건, API 로 세션, scope, 노드 로그 조회 목표를 해소
3. Kubernetes 수집: Collector 의 로그 pipeline, 삭제 유예, chart 로 Kubernetes 로그 수집 목표를 해소

## 참고

- [BEP-1097](BEP-1097-v2-metrics.ko.md): 지표의 label, Collector, data source
- [BEP-1099](BEP-1099-v2-kubernetes-runtime.ko.md): kernel Pod 의 삭제, 커널 로그 요청
- [BEP-1102](BEP-1102-v2-permission-model.ko.md): dangling field 의 판단
