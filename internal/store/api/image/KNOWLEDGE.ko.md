# image store

images table 의 쓰기를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## image row 는 update 와 scan 이 쓴다

- update 는 파생 값(labels 에서 `images.accelerators`)을 읽기 전에 행 잠금을 잡고, 제한 FK 때문에 `purging` 에 머물 요청(deployment revision preset 이 참조하는 image 의 purge 요청)은 같은 잠금 아래에서 conflict 로 거부합니다.
- `images.entrypoint`, `images.cmd` 는 namespace 스캔이 upsert 때마다 image config 의 값으로 변경합니다. NULL 은 읽은 값이 없음(스캔 전이거나 저장할 수 없는 값)이고, 명령이 없는 이미지는 빈 배열입니다.

