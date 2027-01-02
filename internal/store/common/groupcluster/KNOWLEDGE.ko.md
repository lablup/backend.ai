# store groupcluster

resource group 의 cluster 와 그것이 제한하는 배치를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## resource group 과 cluster 는 relation 하나다

- 자원 그룹은 실행 환경 하나에 속한다(`resource_groups.execution_environment_id`). `resource_group_node_label_values` 는 순서가 있는 node label 값을 갖고, 실행 환경마다 유일하다.
- 커널 요청은 agent 의 클러스터의 node label key 와 세션의 자원 그룹이 거기서 고른 값을 한 query 로 읽어 담는다.
- key 가 있고 값이 없으면(그룹이 클러스터에서 빠진 경우) runtime 은 Pod 를 만들지 않고 요청은 재시도한다. key 가 없으면 Pod 는 클러스터의 node label 을 그대로 쓴다.
- 복합 FK `(resource_group_id, execution_environment_id)` 가 값의 실행 환경을 자원 그룹의 것으로 유지한다.
- 둘은 `store/common/groupcluster` 가 저장한다. `Set` 은 자원 그룹의 클러스터와 값을 교체하고, `Leave` 는 자원 그룹에서 뺀다.
- 관계는 자원 그룹의 store 만 쓴다. 자원 그룹이 있는 실행 환경의 purge 와, 고른 값이 있는 실행 환경의 node label key 변경은 conflict 이다.
- worker 와 자원 그룹의 사용 확인은 이 관계를 읽는다. node label key 도 자원 그룹도 없는 환경의 보고는 agent 를 만들지 않는다.
- 자원 그룹의 수정은 agent 가 없는 경우만 클러스터를 처음 정하거나, 변경하거나, 비운다. node label 값은 agent 가 있어도 변경한다.
- 지정된 클러스터는 그룹에 ingress frontend 가 있는 동안에도 유지한다(`HaveIngressFrontends`). 첫 클러스터 지정은 옮기는 route 가 없어 확인하지 않는다.
- 그룹의 클러스터 변경은 이전 클러스터도 잠근다. 그 클러스터의 수정이나 삭제를 기다리고, 그룹이 이미 빠진 경우 충돌로 끝난다.
- 자원 그룹의 수정은 쓴 뒤 그룹을 다시 읽는다. 잠금을 기다린 경우 쓰기의 `RETURNING` 은 기다리기 전의 label 값을 보여 준다.

## 배치는 선택한 label 값의 agent 만 쓴다

- `agents.node_label_value` 는 노드의 그 label 값이다. 값이 없는 agent(`fake`, 실행 환경 없음)는 NULL 이다.
- SQL 함수 `agent_label_selected` 는 값이 NULL 이거나 agent 의 자원 그룹이 그 환경에서 고른 값이면 참이다.
- 배정과 자원 그룹의 남은 자원은 `schedulable` 과 함께 이런 agent 만 대상으로 한다. 읽는 store 들이 서로 import 하지 않아 함수로 둔다.
