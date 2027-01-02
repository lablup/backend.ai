# 세션 로그 조회의 결정

조회의 설계는 [BEP-1103](../../../proposals/BEP-1103-v2-logs.ko.md) 에 있습니다. 이 문서는 조회 계약에 관한 결정입니다.

| 결정 | 고정된 위치 |
|---|---|
| 커서는 data source 마다의 위치와 scope, 기간, kernel, replica, stream, 포함 문자열, 순서의 해시를 담는다. 줄 수는 담지 않아 페이지마다 다를 수 있다 | `internal/domain/sessionlog/cursor.go` |
| 커서는 최신 순 조회의 첫 페이지에서 정한 조회 상한 시각도 담고, 이 시각은 해시에 넣지 않는다. 오래된 순 조회는 실행 중인 세션을 이어 읽으므로 상한을 두지 않는다 | `internal/domain/sessionlog/cursor.go` |
| user, project, domain scope 는 세션과 별도로, 남은 deployment 가 없어도 deployment READ 를 함께 판정한다. 세션 없는 replica 의 줄은 `backendai_sessionless_deployment_id` 로 읽고, 그 줄의 `sessionId`, `kernelId` 는 null 이다 | `internal/domain/sessionlog/sessionlog.go`, `internal/store/api/logquery` |
| global scope 에는 project id label 이 비어 있지 않다는 조건을 붙여, 같은 저장소의 노드 로그는 읽지 않고 세션 없는 replica 의 로그는 읽는다. 값도 `Present` 도 없는 `Condition` 은 plugin 을 호출하기 전에 거부한다 | `internal/domain/sessionlog/sessionlog.go`, `internal/datasourceplugin/logs.go` |
| 커서는 서명하지 않는다. 해시는 다른 조건의 조회에 잘못 사용한 요청을 거부할 뿐 권한을 주지 않는다. scope 조건은 요청마다 권한 판정에서 나온다. 조회 service 는 상한 시각, 입력의 `Until`, 수집 지연 상한 중 가장 이른 값을 사용한다. plugin 은 자기 위치를 client 의 입력으로 검사한다 | `internal/domain/sessionlog/cursor.go`, `internal/domain/logquery/query.go` |
| session scope 의 기본값(main kernel, 세션의 생성과 끝)은 판정 결과에 담긴다. 판정 transaction 에서 읽어 service 가 이 값 때문에 DB 를 다시 읽지 않는다. 기본 시작은 `started_at` 이 아니라 생성 시각이다. 모든 kernel 이 실행 중이 되기 전에도 출력이 있고, 재시작하면 `started_at` 을 다시 기록한다. main kernel 이 없는 세션은 입력에 kernel 이 없는 경우 빈 결과다. kernel 조건이 없으면 모든 kernel 을 읽기 때문이다 | `internal/domain/sessionlog/sessionlog.go` |
| data source 마다의 줄을 하나씩 비교해 합친다. 시각이 같으면 data source id 순이고 최신 순은 그 역순이다. 시각이 없는 줄은 두 순서 모두 먼저다. 저장소 안의 순서는 저장소를 따른다. 남은 줄이 있다고 답한 저장소의 줄을 다 쓰면 페이지를 끝낸다 | `internal/service/logquery/merge.go` |
| data source 는 순서대로 조회하고 시간 한도 하나를 함께 쓴다. 저장소 하나라도 실패하거나 사용할 수 없으면 일부 결과 없이 조회가 실패한다 | `internal/service/logquery/sessions.go` |
| session 조회에 입력의 끝 시각이 없으면 세션이 끝난 시각에 `EndGrace` 를 더한 시각까지 읽어, 종료 중에 쓴 줄을 포함한다. 수집 지연 상한은 항상 적용한다 | `internal/service/logquery/sessions.go` |
| 조회하는 kernel 에 저장된 출력(`kernels.container_log`, v1 에서 이관한 세션)이 있는 session 조회는 그 출력만으로 답한다. 출력은 판정 transaction 에서 읽는다. 줄은 개행으로 나누고, kernel 은 생성 시각, 세션 안의 순번, id 순이며, 커서는 kernel 과 줄 번호를 담는다. 줄 끝의 `\r` 은 뗀다. kernel 이 둘 이상이고 저장된 출력의 합이 `MaxStoredBytes` 를 넘으면 읽기 전에 거부한다 | `internal/store/api/logquery`, `internal/service/logquery/stored.go` |
| 판정 결과의 data source 는 등록된 로그 data source 전부다. 세션이 실행될 때의 노드의 data source 는 저장하지 않는다 | `internal/store/api/logquery` |
| 포함 문자열은 줄 본문의 어디에서든, 단어 중간에서도 대소문자를 구분해 일치한다. 단어 단위 일치는 `error` 에서 `rro` 를 찾지 못한다 | `internal/domain/logquery/query.go` |
| 줄의 id 를 글에서 만드는 일과 위치의 오류는 `logquery` 에 두어, plugin 이 `domain/entity` 를 import 하지 않는다 | `internal/domain/logquery/plugin.go` |
| 형식이 맞는 주소가 지금 `query_urls` 에 없는 위치는 조회 인스턴스가 바뀐 것이라 `InstanceChanged`(409)이고, 형식이 틀린 위치는 잘못된 입력(400)이다 | `internal/datasourceplugin/victorialogs/position.go` |
| replica 를 지정한 조회는 조건을 하나 더 붙이므로 권한이 허용한 범위를 좁히기만 한다. 세션으로 실행한 replica 는 session id, 세션 없이 실행한 replica 는 `backendai_runtime_id` 다. 기록이 없는 replica 는 아무것도 더하지 않는다. 더한 것이 하나도 없으면 조건에 맞는 줄이 없는 채로 조회를 이어 가므로, 읽을 수 없는 replica 와 에러까지 같은 응답이고 replica 의 존재를 알 수 없다. id 의 수는 `MaxSessions` 까지다 | `internal/domain/sessionlog/sessionlog.go`, `internal/service/logquery/sessions.go` |
| 한 page 의 줄의 replica 는 page 를 만든 뒤 session id 또는 replica group 과 runtime id 로 한 번에 읽고, 그 transaction 에서 로그 조회와 같은 권한으로 다시 판정한다. 판정이 거부되면 조회가 실패하고, 거부 대신 범위를 좁히는 user, project, domain scope 는 더는 읽을 수 없는 것의 replica 를 뺀다. 기록된 replica 가 없는 줄의 `replicaId` 는 null 이다 | `internal/store/api/logquery`, `internal/service/logquery/sessions.go` |
