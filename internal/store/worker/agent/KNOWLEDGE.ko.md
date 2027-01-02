# agent worker store

execution environment 의 보고가 agent 를 변경하는 방식입니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## 보고는 node label 로 agent 를 배치한다

- `ReportFromEnvironment` 는 node label key 가 있는 클러스터의 agent 를 그 값을 고른 자원 그룹에 둡니다. 고른 그룹이 없으면 새 agent 는 만들지 않고 있는 agent 는 그대로 둡니다.
- 그 그룹은 `FOR SHARE` 로 잠가 읽습니다. 그룹의 클러스터 변경은 보고를 기다린 뒤 agent 를 보거나, 먼저 커밋해 보고에 그룹이 없게 합니다.
- `ReportFromEnvironment` 는 끝나지 않은 세션의 커널이나 끝나지 않은 세션 없는 replica 가 실행 중인 agent 를 옮기지 않습니다. `force` 없는 api 의 이동과 같습니다. 행 잠금은 보고한 column 의 UPDATE 가 잡은 것입니다. 지정(designate)만 한 세션이 있는 agent 는 그룹을 변경합니다.
- 적용한 결과에는 agent 의 id 와 저장 후의 그룹이 있고, 옮기지 않은 agent 는 이전 그룹입니다. 새 작업을 받는지(`schedulable`)도 있습니다. worker 는 이 값들로 node label 을 씁니다.
- 커널이나 replica 의 `kernel_devices` 기록이 있는 agent 장치는 삭제하지 않습니다. 커널의 장치 종류는 커널의 기록으로 채웁니다.
