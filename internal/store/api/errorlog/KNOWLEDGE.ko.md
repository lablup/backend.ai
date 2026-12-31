# error log store

error log 의 store 입니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## filter 는 함수 값 없이 변환한다

- error log 의 filter 변환은 함수 값 없이 타입 인자를 가진 함수(`valueCond`)가 한 column 의 같음, 다름, 포함 연산을 조건으로 변환한다.
- store 는 pool 을 가지지 않고 모든 읽기와 쓰기를 조립의 `pipeline.Env` 로 실행합니다.
