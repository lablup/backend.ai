# artifact storage store

artifact storage 의 default 표시를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## default 표시는 storage 하나에만 있다

- 기본값을 하나로 제한하는 표시 column(`artifact_storages.is_default`)은 부분 unique index 가 보장한다. 생성이나 수정이 표시를 켜면 같은 transaction 에서 앞의 표시를 먼저 풀고, 다른 transaction 이 같은 표시를 동시에 켠 쪽은 index 가 충돌로 거부한다.

