<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: 삭제 수명의 전이, purge 의 하위 정리와 row 삭제, 끝난 하위와 기록의 처리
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

worker 는 `state` 를 `purging` 으로 전이한 후 끝나지 않은 하위를 직접 삭제하지 않고 하위의 `desired_state` 를 `purged` 나 `terminated` 로 변경합니다. 끝나지 않은 하위가 없으면 끝난 하위와 그 권한 node 를 배치로 나눠 삭제하고, 연결 row, 자기 권한 node 와 역할, 재시도 기록, 자기 row 를 한 트랜잭션에서 삭제합니다.

| 엔티티 | 정리 순서 |
|---|---|
| 사용자 | 배포, 세션, session group, 소유 vfolder, 개인 project, session template, keypair 와 error log, 연결 row, 자기 row |
| project | 배포 그룹, 배포, 세션과 kernel, session group, network, model card, project vfolder, session template, 연결 row, 자기 row |
| domain | project, 사용자, 그 domain 을 참조하는 배포, 세션과 kernel, session group, session template, 연결 row, 자기 row |
| vfolder | mount 가 끝날 때까지 대기한 후 storage 의 파일, 자기 row |

| 실패와 검사 | 규칙 |
|---|---|
| 하위의 실패 | 하위가 재시도하고 상위는 기다림 |
| FK 가 없는 참조 | `vfolders`, `networks` 의 domain, project 참조와 `ON DELETE SET NULL` 인 세션, kernel 의 사용자 참조는 worker 가 직접 확인 |
| model card 가 참조하는 project vfolder | card 가 참조하는 동안 purge 하지 않으므로 project 의 model card 를 먼저 삭제 |
| project 의 끝난 배포 | `terminated` 이고 끝나지 않은 배포 그룹의 구성 배포가 아니며 ingress 가 없고 모든 replica group 의 app Service 가 삭제됨으로 기록되고 fair share 관측이 아직 기록할 replica 가 없는 배포를, 한 트랜잭션에 정한 개수씩 끝난 배포 그룹보다 먼저 삭제. 해제를 요청하지 않은 ingress 는 먼저 해제를 요청 |
| project 의 끝난 세션 | `terminated` 나 `cancelled` 이고 ingress 와 등록된 app Service 가 없고 release 를 기다리는 kernel 과 fair share 관측이 아직 기록할 kernel 이 없으며 의존하는 pending, stopped 세션이 없는 세션을, kernel 과 kernel 의 runtime object 기록과 함께 한 트랜잭션에 정한 row 수 이하로 삭제(kernel 이 더 많은 세션은 하나만). 해제를 요청하지 않은 ingress 는 먼저 해제를 요청. 이어서 참조하는 row 가 없는 session group 과 project 의 session template 을 삭제 |
| `creating` 인 project vfolder | 생성이 성공하거나 실패한 후 purge 를 요청 |

기각한 대안: 하위가 있으면 api 가 409 로 거부하는 방식. worker 도 다시 확인해야 하고 확인과 정리 사이에 하위가 생길 수 있습니다.

### 끝난 하위와 기록

끝나지 않은 하위는 끝날 때까지 기다리고, 끝난 하위는 상위의 purge 가 삭제합니다. 기록은 아래 예외를 빼고 purge 가 삭제하지 않습니다.

| 대상 | 규칙 |
|---|---|
| 끝나지 않은 세션 | `state` 가 `terminated`, `cancelled` 가 아닌 세션(`pending`, `stopped` 포함). 상위가 `desired_state` 를 `terminated` 로 변경하고 끝날 때까지 기다림 |
| 끝난 세션, kernel | 참조하는 project 의 purge 가 삭제. 모든 세션과 kernel 은 project 를 참조함. 그 전에 보존 정책(BEP-1063 의 `sessions`)이 삭제할 수 있음 |
| 사용자 purge 와 세션 | 세션의 사용자 참조는 `ON DELETE SET NULL` 이라 끝난 세션은 사용자 purge 가 삭제하지 않고 project purge 나 보존 정책이 삭제할 때까지 남음. 개인 project 의 세션은 사용자 purge 가 시작한 개인 project 의 purge 가 삭제 |
| 배포, session group | 끝나지 않은 배포는 세션과 같이 종료를 요청하고 기다림. 삭제 순서는 배포(routing 은 cascade), kernel, 세션, session group. `routings.session` 은 RESTRICT 이고 `kernels.session_id` 에는 cascade 가 없음 |
| session template | 사용자 purge 는 그 사용자의 template, project purge 는 project 의 template, domain purge 는 그 domain 을 참조하는 남은 template 을 삭제 |
| 다른 domain 으로 이동한 하위 | domain purge 는 하위 project 와 사용자 외에 그 domain 을 참조하는 배포, 세션, kernel, session group, template 을 project purge 와 같은 규칙으로 정리. 이동한 project 의 세션, 이동한 사용자의 template 도 옛 domain 을 참조함 |
| FK | 세션, kernel, 배포, session group, session template 의 domain, project 참조는 FK 로 유지. 정리 순서를 빠뜨리면 상위 row 의 삭제가 FK 위반으로 실패 |

| 기록 | 규칙 |
|---|---|
| 전이 history | purge 가 삭제하지 않음. FK 없이 대상의 id 로 남고 삭제는 BEP-1095 의 보존 규칙(자동 삭제는 기본 꺼짐)을 따름. 삭제된 엔티티의 전이 history 는 global read 권한으로 조회 |
| 사용량 기록, 감사 기록 | purge 가 삭제하지 않음. FK 없이 대상의 id 나 이름으로 남고 보존 정책(BEP-1063)이 기간이 지난 row 를 삭제 |
| 사용자와 함께 삭제되는 기록 | `login_history`, `login_sessions` 는 FK cascade 로, `error_logs` 는 사용자 purge 가 삭제 |
| 이름으로 참조하는 기록과 설정(`domain_usage_buckets`, `domain_fair_shares` 등) | 같은 이름으로 새로 만든 엔티티의 값과 구분되지 않음 |

기각한 대안: 세션, kernel 의 상위 FK 를 `ON DELETE CASCADE` 나 `SET NULL` 로 변경하는 방식. 끝나지 않은 세션이 상위와 함께 삭제되거나 소유를 잃고, 정리 순서를 빠뜨린 경우를 FK 가 잡지 못합니다.

기각한 대안: 끝난 세션, kernel 을 기록으로 남기는 방식. 남은 row 의 FK 때문에 상위를 삭제할 수 없습니다. 세션의 상태 변경과 사용량은 전이 history 와 사용량 기록이 가집니다. Python 구현(`ProjectSessionPurger`, `ProjectKernelPurger`)도 project 를 삭제할 때 자원을 사용하는 kernel 이 있으면 거부하고 나머지 세션과 kernel 을 삭제하며, Slurm 은 job 이 실행 중인 account 의 삭제를 거부하고 job 회계 기록은 남깁니다.

기각한 대안: 끝난 하위를 자기 row 와 한 트랜잭션에서 모두 삭제하는 방식(Python 구현). 하위 수에 한도가 없어 트랜잭션과 잠금 시간이 길어집니다. 보존 정책(BEP-1063)도 배치로 나눠 커밋합니다.
