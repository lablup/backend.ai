# session template store

session template 의 purge 와 update 를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## session template 에는 desired state 가 없다

- session template(`store/api/sessiontemplate`)은 desired state 가 없으므로 purge 가 행을 바로 삭제하고(`standard.PurgeNow`), soft delete 된 template 만 purge 합니다. kernel group, 환경 변수, resource slot, mount 는 자식 table 의 행이며 update 가 전체를 변경합니다.
- 삭제한 session template 의 update 는 `lifecycle.Conflicts.Update` 의 충돌 `the session template is deleted` 로 응답한다.
