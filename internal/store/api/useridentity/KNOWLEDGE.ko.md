# user identity store

로그인이 쓰는 store 입니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## 로그인은 gate 판정 없이 쓴다

- 로그인(`useridentity`: 외부 identity 연결, 첫 로그인의 사용자 생성)은 `pipeline.WriteAsLogin` 으로 실행합니다. login method plugin 이 identity 를 검증했으므로 gate 판정이 없습니다. actor 는 worker 이고, pipeline(step 은 position, tx, body, audit)이 같은 transaction 에서 생성, 연결, 멤버십 동기화가 추가하거나 제거한 멤버십마다 audit 항목(이메일 소유 확인의 변경 포함, 요청자와 실행 사용자는 로그인한 사용자)을 기록하고, commit 후 그 사용자의 write position 과 멤버십 동기화가 권한 graph 를 변경한 경우 권한 position 을 기록합니다. store 는 audit 항목을 직접 기록하지 않습니다. 오류는 전체를 rollback 하므로 실패해도 commit 해야 하는 로그인은 실패를 값으로 돌려줍니다. email 을 소문자로 비교하는 store query 는 `ix_users_lower_email` 을 사용하고, `uq_users_email` 은 정확한 값 기준이므로 소문자 email 조회는 최대 2행을 읽어 둘 이상이면 모호한 것으로 보고 `ErrConflict` 로 처리합니다. 로그인 이름 조회는 `login.PickUser` 로 사용자를 고르고(정확한 이메일, 정확한 사용자명, 소문자 이메일 한 명 순), 모호한 이름은 없는 사용자와 같은 답으로 처리해 이름으로 사용자 존재를 알 수 없게 합니다. 사용자가 자기 자신에게 하는 동작(TOTP key)의 writer 는 `pipeline.OwnActor` 를 구현합니다. gate 단계가 요구 사항을 결정하기 전에 다른 사용자로 동작하는 요청을 Forbidden 과 `denied` audit 항목으로 거부합니다. 입력 거부와 서버 장애를 가르는 store 는 `errcode.IsRejection` 과 `errcode.IsConflict` 를 사용하고, `db.UniqueViolated` 는 드라이버 오류만 확인합니다.
- 이메일 연결은 user row 를 `FOR UPDATE` 로 잠급니다. 그 사용자의 다른 identity 삽입도 차단합니다. identity 는 다음 statement 에서 읽습니다. 잠그는 statement 의 subquery 는 잠금 전의 snapshot 을 읽습니다.
- 소유가 확인되지 않고 identity 가 없는 계정의 이메일 연결은 계정을 가진 쪽이 계속 들어올 수 있는 것을 없앱니다: 비밀번호, TOTP key, SSH key, 로그인 session, CLI 와 personal 토큰, 앱 접근 토큰, 로그인 challenge. 비밀번호 변경은 로그인 session 만, identity 재확인은 session 과 토큰을 끝내지만, 여기서는 가진 쪽이 그 사용자가 아닐 수 있습니다.
- 계정 takeover 의 audit 항목은 실제로 삭제한 것만 적으므로, update 가 삭제하기 전의 비밀번호와 TOTP key 유무를 잠근 row 에서 함께 읽습니다.
- 로그인은 gate 가 필요 없으므로 `New` 는 `pipeline.Env` 의 `Gate` 를 요구하지 않습니다.
- 멤버십 동기화는 project 가 직접 가지지 않은 사용자를 추가합니다(`graph.DirectMembers`). 자원 그룹만 공유하는 사용자도 추가합니다.
