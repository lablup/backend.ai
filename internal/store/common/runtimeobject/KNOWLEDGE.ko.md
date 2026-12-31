# store runtimeobject

대상의 외부 객체 기록을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## 외부 객체는 대상별로 관측한다

| 패키지 | 하는 일 | api | worker |
|---|---|---|---|
| `runtimeobject` | 대상의 외부 객체 등록, 보고 기록(`observed_at` 이 새로운 때만 최신 값, state 가 바뀔 때만 이력 row), 대상으로 읽기, purge 때 삭제, 보고를 남기지 않는 작업(사용량 계산)이 끝나면 key 로 삭제 | 보고 기록, 객체의 첫 보고 등록 | 등록, 보고 기록(놓친 보고 비교), 읽기, purge, key 로 삭제 |

- `runtime_objects` 와 `runtime_observations` 는 외부 실행 환경의 관측을 담습니다(BEP-1087). `runtime_observations` 는 `(runtime_object_id, target_type, target_id)` 복합 FK 로 대상이 같은 `runtime_objects` row 만 참조합니다.
