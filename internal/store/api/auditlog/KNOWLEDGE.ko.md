# audit log store

audit log 의 읽기를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## audit log 는 standby 에서 읽는다

- audit log 읽기는 `ReadStandbyPermissionOnly` 로 선언하고, 쪽의 scope 는 쪽을 읽은 뒤 statement 하나로 읽는다.
- `pipeline.Env` 의 `Audit` 은 성공한 export 의 기록을 남기고, 조회는 기록을 남기지 않습니다.
