# entity label store

label 의 쓰기를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## label 쓰기는 소유자를 지정한다

- label 에 쓰는 동작은 owner 를 이름으로 가리키므로 store 가 gate 가 판정하기 전에 primary 에서 label 의 owner 를 읽고, 본문이 그 row 를 다시 확인한다.
