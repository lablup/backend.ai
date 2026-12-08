<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: 삭제 수명의 전이, purge 의 하위 정리와 row 삭제
depends-on: [execution.ko.md]
-->

# BEP-1087: 삭제 수명 reconcile

## 설계

### 삭제 수명의 전이

![삭제 수명의 요청과 상태](deletion.ko.svg)

domain, project, 사용자, vfolder, image 의 삭제 수명은 현재 상태 `state`(`ready`, `deleted`, `purging`, history 에만 `purged`)와 purge 요청 `desired_state`(`purged`, 처리할 요청이 없으면 NULL)입니다. soft delete, restore 는 api 가 요청 안에서 `state` 를 변경하고, worker 는 `desired_state` 가 `purged` 인 row 의 `state` 를 `purging` 으로 전이해 정리하며, purge 가 실패하면 `purging` 을 유지한 채 간격을 늘려 재시도합니다. row 는 worker 만 삭제합니다.

| 변경 | 기록 |
|---|---|
| `state` 의 `ready` ↔ `deleted` | api. delete, restore 요청. vfolder 는 `failed` 에서도 `deleted` 로 전이하고 restore 하면 삭제 전 값(`deleted` 로 전이한 history row 의 `from_state`)으로 돌아감 |
| `desired_state` 의 NULL → `purged` | api. purge 요청. `state` 가 `deleted` 인 경우만 받음. 되돌릴 수 없고 다시 요청하면 같은 엔티티 |
| `desired_state` 의 NULL → `purged` | worker. 소유자 purge 의 하위 |
| `state` 의 `ready`, `deleted` → `purging`, row 삭제 | worker. 정리를 시작하면 `purging`, 정리가 끝나면 row 삭제와 `purged` 기록(history). 소유자 purge 의 하위는 `ready`(vfolder 는 `failed` 도)에서 바로 전이 |

| 항목 | 규칙 |
|---|---|
| `deleted_at` | `state` 와 같은 update 에서 기록. CHECK 로 `state` 가 `deleted`, `purging` 이면 NOT NULL, 그 밖은 NULL |
| 처리할 요청 조회 | worker 는 `desired_state IS NOT NULL` 부분 index 로 조회 |
| 강제 purge | `force_requested_at` 을 함께 씀 |
| 오래 걸리는 purge | `purging` 부분 index 로 조회하고, 시도 횟수와 경과 시간을 지표로 내보냄 |
| role, role preset, artifact | 외부 정리가 없어 purge 가 요청 안에서 row 를 삭제. `state` 는 `ready`, `deleted` 이고 `desired_state` 없음 |
| keypair, 자원 그룹, container registry | `desired_state` 없음. soft delete 없이 purge |

기각한 대안: `desired_state` 만 두는 방식. worker 가 정리를 시작하지 않은 경우와 정리 중인 경우를 구분하지 못합니다. Kubernetes 의 Namespace 도 삭제 요청 후 phase 를 `Terminating` 으로 두고, 실패는 phase 가 아닌 condition 으로 둡니다.

기각한 대안: soft delete, restore 도 `desired_state` 로 요청하고 worker 가 `state` 를 따라가는 방식. worker 가 할 일이 없는데 요청과 상태가 다른 구간이 생기고, 읽는 쪽(로그인, 하위의 생성)이 어느 column 을 볼지 정해야 합니다.

### 업무 상태와 속성

![사용자와 vfolder 의 상태와 속성](state-entity-values.ko.svg)

삭제 수명과 독립적인 값은 다른 column 에 두므로 복원한 후에도 남습니다.

| 엔티티 | 규칙 |
|---|---|
| 사용자 | 비활성 여부와 이메일 확인은 속성. `state` 가 `ready` 이고 활성이며 이메일을 확인한 경우만 로그인 |
| vfolder 의 생성 | `state`: api 는 `creating` 을 기록하고 worker 가 storage 에 만들거나 복제해 `ready`, `failed` 로 전이. 삭제 수명의 `deleted`, `purging` 은 다른 엔티티와 같음 |
| vfolder 의 delete | `state` 가 `ready`, `failed` 인 경우만 받음. mount 나 clone 중에는 409 |
| image | registry 존재 여부를 상태로 두지 않음 |

### purge 의 정리

![purge 의 정리 순서](purging.ko.svg)

worker 는 `state` 를 `purging` 으로 전이한 후 하위를 직접 삭제하지 않고 하위의 `desired_state` 를 `purged` 나 `terminated` 로 변경합니다. 남은 하위가 없으면 연결 row, 권한 node 와 역할, 재시도 기록, 자기 row 를 한 트랜잭션에서 삭제합니다.

| 엔티티 | 정리 순서 |
|---|---|
| 사용자 | 배포, 세션, 소유 vfolder, 개인 project, 연결 row, 자기 row |
| project | 배포, 세션, project vfolder, model card 와 network, 연결 row, 자기 row |
| domain | project, 사용자, 연결 row, 자기 row |
| vfolder | mount 가 끝날 때까지 대기한 후 storage 의 파일, 자기 row |

| 실패와 검사 | 규칙 |
|---|---|
| 하위의 실패 | 하위가 재시도하고 상위는 기다림 |
| FK 가 없는 참조 | `vfolders`, `networks` 의 domain, project 참조는 worker 가 직접 확인 |

기각한 대안: 하위가 있으면 api 가 409 로 거부하는 방식. worker 도 다시 확인해야 하고 확인과 정리 사이에 하위가 생길 수 있습니다.
