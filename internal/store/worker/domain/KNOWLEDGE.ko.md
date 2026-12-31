# domain worker store

domain purge 의 worker store 입니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## domain purge 는 project 를 읽는다

- 다른 table 의 외래 키로 도메인에 이어지는 table 은 도메인 purge 조회에서 따로 읽지 않는다. `networks` 는 project 에 속하므로 도메인 purge 는 project 만 읽는다.
