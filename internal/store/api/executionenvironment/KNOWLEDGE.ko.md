# execution environment store

execution environment 의 column 타입을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## environment 는 타입이 있는 id 와 jsonb map 을 쓴다

- 실행 환경 table(`execution_environments`)과 `agents.execution_environment_id` 는 `sqlc.yaml` override 로 `entity.ExecutionEnvironmentID` 타입이다. `agents.execution_environment_id` 는 nullable 이라 포인터이다. 실행 환경의 장치 속성 map column(`gpu_device_attributes`)은 jsonb 이고 sqlc 에서는 `[]byte` 이며, store 가 `domain/executionenvironment` 의 `DecodeStringMap`, `EncodeStringMap` 으로 변환한다.

