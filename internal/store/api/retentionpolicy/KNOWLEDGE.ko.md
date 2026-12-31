# retention policy store

보존 기간의 저장 형태를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## 보존 기간은 일 단위다

- `retention_policies.retention_period` 는 `make_interval(days => ...)` 로 일 단위로 쓰는 interval 이다. store 는 interval 의 month, day, microsecond 로 일 수를 읽는다.
