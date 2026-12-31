# user store

user 의 생성과 update 를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## user 생성은 연결을 트랜잭션 하나로 쓴다

- 사용자 create 는 한 트랜잭션에서 행, node, preset 역할, 사용자, 도메인, public 범위의 auto_assign 역할, 개인 project(이름은 `project.PersonalName`, 이어서 `-2` 에서 `-999`, 그다음 사용자 id)와 그 소유자 가입, 도메인의 model-store project 전부와 `projectIds` 가입(중복은 한 번, 개인 project 는 뺀다. 순서는 project 없음 404, `projectIds` 에만 거는 gate `project.JoinOperation`, 다른 도메인 400, `project.CheckJoin` 409이고 가입 전에 project node 의 `ProvisionGlobal` 을 호출한다), 사용자와 그 개인 project 의 자원 정책, 스토리지 정책 READ 공유를 처리한다. project create 도 같은 방식으로 정책을 공유한다. 정책을 변경하는 update 는 그 공유를 변경하고, 비밀번호를 설정하는 update 는 사용자의 `login_sessions` 를 삭제한다. superadmin 이 아닌 사용자가 자신을 update 하면 403 이다(`updateMyUser` 사용).
- 쓰기는 `pipeline.Env` 의 primary pool 에서 실행하고, `ReadStandby` 로 선언한 읽기는 standby pool 을 사용할 수 있습니다.
- 후속: `domainId` update 는 400 으로 거부하고, 도메인 create 는 그 도메인의 model-store project 를 만들지 않으므로 그런 도메인의 사용자 create 는 model-store project 에 가입시키지 않는다.
