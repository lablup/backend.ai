# metric preset store

category 아래 preset 목록을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## category 아래의 preset 은 nested read 다

- category 아래 preset 목록은 `pipeline.ReadNested` 이다. 부모의 gate 는 category 의 READ, 끝의 gate 는 preset 의 READ 이고, 읽을 수 없는 preset 을 뺀 뒤에 쪽을 자른다.
