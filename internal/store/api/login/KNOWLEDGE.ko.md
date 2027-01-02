# login store

로그인 경로와 로그인 실패 기록을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## 로그인은 gate 없이 증명하고 실패는 제한한다

- login store(`store/api/login`)는 gate 를 사용하지 않고, credential, challenge, 세션 cookie 가 요청을 증명한다. challenge 는 text 의 hash 와 login-start cookie 의 hash 를 함께 찾고, 사용하면 삭제하므로 다른 cookie 로는 그대로 남는다. 실패 한도를 넘은 login key 의 답은 `errcode.TooManyRequests`(429)이다.
- 로그인 실패는 `login_failures`(credential 실패는 `(provider_slug, login_name, client_ip)` 마다, 2단계 실패는 `(user_id, client_ip)` 마다 센다. row 는 실패 횟수와 그 횟수를 잊는 시각을 가진다)에 둔다. main 은 같은 값을 세션 저장소의 `login_history_<name>` 키에 두고, 한도는 10회, 차단은 1200초다(`loginfailure.Default`). 한도에 이르는 실패부터 `expires_at` 까지 차단하고, 차단 중의 실패는 차단을 늘리지 않는다. login method instance 의 group claim 값은 JSON column 이 아니라 `auth_provider_project_relations` 에서 project 에 대응한다.
- 로그인한 사용자의 TOTP 변경은 요청자가 있으므로 읽기를 `user` 의 READ 와 본인 한정으로 판단하고(`OwnUserByID`, `loginfailurestore.Store.CheckOwn`), 로그인 경로는 gate 없이 읽는다(`UserByID`, `Check`). `loginfailurestore.Deps.Pipeline.Gate` 는 `Check` 의 public scope 와 `CheckOwn` 의 READ 판단에 모두 사용한다. 틀린 코드의 횟수는 login 과 같이 gate 없이 기록하고 초기화한다. 거부된 변경은 되돌려지고 횟수는 남아야 하기 때문이다.
- act-as 헤더(`api/middleware.ActAs`)는 대상을 gate 없이 `UserByID` 로 읽는다. middleware 가 읽기 전에 요청자의 로그인 세션과 superadmin 역할을 확인한다.

## 로그인 경로는 자기 진입점으로 읽고 쓰고 끝낸다

- 요청자를 알기 전의 로그인은 `ReadPublic` 으로 읽고, `WriteAsWorker` 로 쓰고(history row, challenge, 세션, v1 password 의 새 hash. 새 hash 는 history row 를 쓰지 않습니다), `WriteAsLogin` 으로 로그인을 끝냅니다.
- 동작마다 struct 하나가 `PublicReader`, `WorkerWriter`, `LoginWriter` 중 하나를 구현합니다(`publicRead` 가 operation 과 read target 을 줍니다). `Complete` 는 사용자의 write position 과 새 password 의 감사 항목을 기록합니다.
- acting user 의 TOTP 쓰기(`BeginTOTP`, `ChangeTOTP`)는 gate 판정(사용자 UPDATE)이 있는 `pipeline.Write` 로 실행합니다. writer 가 `pipeline.OwnActor` 를 구현해 다른 사용자로 행동하는 요청은 `denied` 감사 항목과 함께 Forbidden 입니다.
- 그 전의 읽기(`OwnUserByID`, `loginfailure.Store.CheckOwn`)는 사용자 READ, `SelfOnly` 의 `pipeline.Read` 입니다. 로그인 경로는 `UserByID`, `Check` 를 사용합니다.
