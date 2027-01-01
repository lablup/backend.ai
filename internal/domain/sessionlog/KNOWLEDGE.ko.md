---
name: v2-session-log-decisions
type: decision-table
description: "Decisions of the session log query: the cursor, the store position, the session scope defaults"
scope: internal/domain/sessionlog
keywords: [session log, cursor, log data source, LogSource, logquery]
sources:
  - internal/domain/logquery
  - internal/service/logquery
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: stable
---

# 세션 로그 조회의 결정

조회의 설계는 [BEP-1103](../../../proposals/BEP-1103-v2-logs.ko.md) 에 있습니다. 이 문서는 조회 계약에 관한 결정입니다.

| 결정 | 고정된 위치 |
|---|---|
| 커서는 data source 마다의 위치와 scope, 기간, kernel, stream, 포함 문자열, 순서의 해시를 담는다. 줄 수는 담지 않아 페이지마다 다를 수 있다 | `internal/domain/sessionlog/cursor.go` |
| 커서는 최신 순 조회의 첫 페이지에서 정한 조회 상한 시각도 담고, 이 시각은 해시에 넣지 않는다. 오래된 순 조회는 실행 중인 세션을 이어 읽으므로 상한을 두지 않는다 | `internal/domain/sessionlog/cursor.go` |
| 커서는 서명하지 않는다. 해시는 다른 조건의 조회에 잘못 사용한 요청을 거부할 뿐 권한을 주지 않는다. scope 조건은 요청마다 권한 판정에서 나온다. 조회 service 는 상한 시각, 입력의 `Until`, 수집 지연 상한 중 가장 이른 값을 사용한다. plugin 은 자기 위치를 client 의 입력으로 검사한다 | `internal/domain/sessionlog/cursor.go`, `internal/domain/logquery/query.go` |
| session scope 의 기본값(main kernel, 세션의 시작과 끝)은 판정 결과에 담긴다. 판정 transaction 에서 읽어 service 가 DB 를 한 번만 읽는다 | `internal/domain/sessionlog/sessionlog.go` |
