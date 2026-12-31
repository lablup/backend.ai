# metric chart store

metric chart 쓰기의 lock 을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## chart 쓰기는 user row 를 먼저 잠근다

- `metric_charts.target_id` 에는 외래 키가 없다. 대상 entity 를 purge 해도 차트는 남는다. 사용자당 상한은 생성 transaction 이 `users` row 를 `FOR NO KEY UPDATE` 로 잠근 후 세어 동시 생성도 넘지 않는다. 차트의 모든 쓰기는 user purge(`users`, 그다음 cascade)와 같이 `users` row 를 먼저 잠그고(생성 외에는 `FOR SHARE`) 차트 row 를 잠근다.
