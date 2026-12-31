# history 조회 store

API 서버의 history 조회를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## history 조회는 table 둘을 읽는다

- API 서버의 history 조회(`store/api/history`)는 `transition_history` 와 함께 `runtime_observations` 를 읽어 최신 순으로 합칩니다. 관측은 category `observed_state` 의 기록이며, `to_state` 는 관측한 state, `from_state` 는 같은 외부 객체의 앞 관측의 state 이고 actor 는 없습니다. actor 나 `from_state` 조건은 관측을 제외합니다. offset 쪽은 두 table 을 쪽의 끝까지 읽으므로 `Options.MaxOffset` 이 offset 을 제한합니다. category 조건이 한 table 만 고르면 그 table 만 읽습니다. cursor 쪽은 두 table 의 항목을 `(created_at, id)` 의 최신 순으로 정렬합니다.
- store 의 `pipeline.Env` 에 recorder 가 있어도 조회는 감사 기록을 남기지 않습니다.
