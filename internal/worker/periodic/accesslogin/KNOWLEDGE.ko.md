# 끝난 접근 로그인 작업

worker 작업은 더 쓸 수 없는 접근 로그인을 삭제한다.

## 끝난 접근 로그인은 worker 의 주기 작업이 삭제한다

| 결정 | 고정된 위치 |
|---|---|
| lease `ingress_access_login` 의 작업이 1분마다, 앱 쿠키가 되지 않고 코드가 만료된 접근 로그인과 끝난 로그인 세션의 접근 로그인을 삭제한다. 실행 환경이 없어도 실행한다. 한 문장은 1000 row 까지이고, 남은 row 가 없을 때까지 이어서 실행한다 | `internal/worker/periodic/accesslogin/job.go` |
| 로그인 세션은 취소나 무효화되었거나, 만료되었거나, 유휴 시간 상한(7일) 동안 사용하지 않은 경우 끝난다. 사용자의 비활성화와 UPDATE 해지는 되돌릴 수 있으므로 삭제하지 않는다 | `internal/store/worker/accesslogin/queries.sql` |
| 다른 트랜잭션이 잠근 row 는 건너뛰고 다음 주기에 읽는다. 코드 교환 중인 row 를 기다리지 않고, 교환된 row 에는 코드의 만료가 없어 삭제 대상이 아니다 | `internal/store/worker/accesslogin/queries.sql` |
| 코드와 세션의 시각은 manager 의 시계로 정하고 작업은 worker 의 시계로 비교한다. 만료와 유휴 시간 상한이 지난 뒤 1분의 여유가 지난 row 를 삭제한다. 취소와 무효화는 여유 없이 삭제한다 | `internal/worker/periodic/accesslogin/job.go` |
| 한계: 로그인 확인의 횟수에는 상한이 없다. 사용하지 않은 코드의 row 는 코드의 1분, 여유 1분, 다음 주기까지 남고, 앱 쿠키가 된 row 는 로그인 세션이 끝날 때까지 남는다 | `internal/api/middleware/applogin.go` |
