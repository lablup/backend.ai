# 세션 로그 조회의 결정

조회의 설계는 [BEP-1103](../../../proposals/BEP-1103-v2-logs.ko.md) 에 있습니다. 이 문서는 조회 계약에 관한 결정입니다.

| 결정 | 고정된 위치 |
|---|---|
| 커서는 data source 마다의 위치와 scope, 기간, kernel, stream, 포함 문자열, 순서의 해시를 담는다. 줄 수는 담지 않아 페이지마다 다를 수 있다 | `internal/domain/sessionlog/cursor.go` |
| 커서는 최신 순 조회의 첫 페이지에서 정한 조회 상한 시각도 담고, 이 시각은 해시에 넣지 않는다. 오래된 순 조회는 실행 중인 세션을 이어 읽으므로 상한을 두지 않는다 | `internal/domain/sessionlog/cursor.go` |
| global scope 에는 session id label 이 비어 있지 않다는 조건을 붙여, 같은 저장소의 노드 로그를 읽지 않는다. 값도 `Present` 도 없는 `Condition` 은 plugin 을 호출하기 전에 거부한다 | `internal/domain/sessionlog/sessionlog.go`, `internal/datasourceplugin/logs.go` |
| 커서는 서명하지 않는다. 해시는 다른 조건의 조회에 잘못 사용한 요청을 거부할 뿐 권한을 주지 않는다. scope 조건은 요청마다 권한 판정에서 나온다. 조회 service 는 상한 시각, 입력의 `Until`, 수집 지연 상한 중 가장 이른 값을 사용한다. plugin 은 자기 위치를 client 의 입력으로 검사한다 | `internal/domain/sessionlog/cursor.go`, `internal/domain/logquery/query.go` |
| session scope 의 기본값(main kernel, 세션의 시작과 끝)은 판정 결과에 담긴다. 판정 transaction 에서 읽어 service 가 DB 를 한 번만 읽는다 | `internal/domain/sessionlog/sessionlog.go` |
| 포함 문자열은 줄 본문의 어디에서든, 단어 중간에서도 대소문자를 구분해 일치한다. 단어 단위 일치는 `error` 에서 `rro` 를 찾지 못한다 | `internal/domain/logquery/query.go` |
| 줄의 id 를 글에서 만드는 일과 위치의 오류는 `logquery` 에 두어, plugin 이 `domain/entity` 를 import 하지 않는다 | `internal/domain/logquery/plugin.go` |
