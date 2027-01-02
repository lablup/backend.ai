# store devicecount

agent 의 device 읽기를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## agent 의 device 와 GPU 점유는 한 곳에서 읽는다

| 패키지 | 하는 일 | api | worker |
|---|---|---|---|
| `devicecount` | agent 의 장치, 커널과 세션 없는 replica 가 잡은 GPU 읽기(BEP-1105, BEP-1110). 통 장치를 하나라도 받은 replica 는 받은 장치를 모두 통 장치로 세고, 통 장치가 없는 replica 는 받은 메모리를 공유 메모리로 셈. entity store 가 `domain/gpufit` 으로 셈. 묶음도 장치도 기록이 없는 GPU 커널이나 장치 기록이 없는 GPU replica 가 있는 agent 는 남은 수 0, GPU 를 배치하지 않음 | 배치 계산, 자원 그룹의 장치 수 | 배치 |
