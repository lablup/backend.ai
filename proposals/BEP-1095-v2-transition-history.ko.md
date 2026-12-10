# v2 전이 history

## 목표

v2 의 모든 엔티티와 field 가 요청과 상태의 변경을 공통 table 하나에 기록하고, 기존 history 를 멈추지 않고 옮깁니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 상태 column | `desired_state`, `state` column 이 없음(`migrations/0001_initial_schema.sql`) | 엔티티마다 두 column 의 값과 허용 전이가 domain 패키지에 선언됨 | (이슈 미정) |
| 공통 전이 history | 엔티티별 history table 5개(`migrations/0001_initial_schema.sql`) | 모든 엔티티와 field 의 전이가 `transition_history` 하나에 쌓임 | (이슈 미정) |
| 전이 기록 | 전이를 기록하는 store 함수가 없음(`internal/store`) | 상태 update 와 history insert 가 한 트랜잭션에서 기록됨 | (이슈 미정) |
| 기존 history 이전 | 복사 경로가 없음(`internal/worker`) | 서버 시작 후 최근 180일이 중복 없이 복사됨 | (이슈 미정) |

## 목표가 아닌 것

- 요청, 상태, 관측의 구분: BEP-1084 에서 다룹니다.
- history 조회 API(offset, cursor, 관측 history 와 합치기): BEP-1086 에서 다룹니다.
- 엔티티별 상태 전이, worker 루프, 관측 table: BEP-1087 에서 다룹니다.
- replica 수, 리비전의 변경 기록: 감사 기록에서 다룹니다.

## 설계

### 상태 column

![상태 column 과 전이 history](BEP-1095/transition-history.ko.svg)

worker 가 처리할 요청은 `desired_state`, 현재 상태는 `state` column 이고, history 의 `category` 가 어느 상태인지 나타냅니다. 값, 허용 전이, 기록하는 쪽(api, worker)은 엔티티의 domain 패키지 한 곳에 선언하고, 실행 엔티티는 `state_changed_at` 도 둡니다. 한 트랜잭션 안에서 지나가거나 다른 값으로 계산할 수 있는 중간 값은 `state` 에 두지 않고 history 의 `phase` 로 남깁니다.

| 엔티티, field | `desired_state` | `state` |
|---|---|---|
| domain, project, 사용자, image, container registry | `purged`. 처리할 요청이 없으면 NULL | `ready`, `deleted`, `purging`, `purged`(row 를 삭제하는 트랜잭션에서 history 에만 기록, row 는 갖지 않음). container registry 는 soft delete 가 없어 `deleted` 가 없음 |
| vfolder | `purged`. 처리할 요청이 없으면 NULL | `creating`, `ready`, `failed`, `deleted`, `purging`, `purged`(위와 같음) |
| session | `running`, `stopped`, `terminated` | `pending`, `reserved`, `preparing`, `creating`, `running`, `stopping`, `stopped`, `terminating`, `terminated`, `cancelled` |
| kernel | 없음. session 을 따름 | `pending`, `preparing`, `prepared`, `creating`, `running`, `terminating`, `terminated`, `cancelled` |
| deployment | `ready`, `terminated` | `pending`, `deploying`, `rolling_back`, `ready`, `terminating`, `terminated` |
| replica group | 없음. worker 가 결정 | `deploying`, `ready`, `terminating`, `terminated` |
| replica | 없음. worker 가 결정 | `creating`, `running`, `terminating`, `terminated` |

| `state` 의 값을 두는 기준 | 예 |
|---|---|
| 되돌릴 수 없는 작업을 시작함 | `terminating`, `stopping`, `purging` |
| 오래 머물고 사용자가 알아야 함 | `preparing`, `creating`, `deploying` |
| 요청이 아니라 시스템이 시작함 | 선점의 `stopping`, 커널 종료의 `terminating` |
| 결정이나 자원 점유가 달라짐 | `reserved`, `rolling_back` |

기각한 대안: 상태를 담는 jsonb 와 세부 단계 column(`sub_status`). jsonb 는 키별 통계와 값 검증이 없고, 세부 단계는 상위 상태와 어긋날 수 있습니다.

### history table

![history row 의 예](BEP-1095/history-rows.ko.svg)

모든 엔티티의 전이를 `transition_history` 하나에 기록합니다. 대상(`target`)은 상태가 바뀐 엔티티나 field 입니다. 권한은 대상의 엔티티로 판정하고, field 는 소속 엔티티를 조회해 판정합니다.

| column | 내용 |
|---|---|
| `id`, `created_at`, `updated_at` | UUIDv7, 기록 시각, 연속 실패를 합친 시각 |
| `target_type`, `target_id` | 상태가 바뀐 엔티티나 field. FK 없음 |
| `category`, `from_state`, `to_state` | `desired_state`, `state` 중 하나와 이전, 이후 상태. DB 는 문자열, API 는 `category` 만 enum. 생성은 `from_state` 가 NULL. history 조회는 `runtime_observations` 의 `observed_state` 를 합쳐 보이고 이 table 에는 `observed_state` row 가 없음(BEP-1086) |
| `actor_type`, `actor_id` | `actor_type` 은 NOT NULL 이고 `user` 또는 `worker`. `actor_id` 는 사용자일 때만 채움. API 는 GraphQL interface `TransitionHistoryActor { type }` 와 구현 `TransitionHistoryUserActor { type, userId }`, `TransitionHistoryWorkerActor { type }`, REST 는 `discriminator: type` 인 `oneOf` |
| `phase`, `result`, `error_code`, `message`, `attempts` | 처리 단계, 결과와 사유, 시도 횟수 |
| `sub_steps` | jsonb. filter 하지 않는 상세 기록 |

| index | 쓰는 조회 |
|---|---|
| `(target_id, created_at DESC, id DESC)` | 대상의 전이. 엔티티와 그 field 를 함께 볼 때는 `target_id` 목록으로 조회 |

기각한 대안: 권한을 판정할 엔티티를 따로 저장하는 column. history 500만 row 에서 `target_id` 목록 조회가 session 과 커널 4개는 1ms, replica 2,000개인 deployment 는 6ms 입니다(PostgreSQL 16.3).

### 기록 규칙

![전이 기록의 순서](BEP-1095/transition-write.ko.svg)

store 의 함수 하나가 엔티티 update 와 history insert 를 같은 트랜잭션에서 하고, update 가 0행이면 history 도 쓰지 않습니다.

| 항목 | 규칙 |
|---|---|
| 조건 | update 의 조건에 이전 상태를 포함. `desired_state` 의 update 는 현재 `state` 도 포함 |
| row 수 | 바뀐 column 마다 하나. 생성은 첫 `state` 와, 있으면 첫 `desired_state` 를 함께 기록 |
| 요청 | `desired_state` 의 변경과 api 가 변경한 `state`(soft delete, restore)를 요청자와 함께 기록. 값이 그대로인 요청은 기록하지 않음 |
| purge 완료 | worker 가 purge 한 row 를 삭제할 때 같은 트랜잭션에 `state` `purging` → `purged`(worker)를 기록 |
| 합치기 | 같은 대상과 column 의 최신 row 가 실패이고 phase, 이전과 이후 상태, 에러 코드가 같은 경우만 `attempts` 를 올림. 성공은 합치지 않음 |
| 상태가 그대로인 row | 실패와 세부 단계의 완료. `from_state` 와 `to_state` 가 같고 단계는 `phase` 에 기록. 상태에 들어간 시각 조회에서 제외 |
| 기록하지 않음 | 관측 값(`runtime_observations` 에 따로 쌓음)과 속성의 변경. 관측으로 전이한 경우 사유와 관측 시각을 전이 row 에 남김. replica 수, 리비전의 변경은 감사 기록에 남김. 현재 상태의 기준은 엔티티 row 이고 history 로 판정하지 않음 |

### 이전과 보존

![기존 history 의 이전](BEP-1095/history-import.ko.svg)

전환 때는 빈 `transition_history` 만 만들어 기존 row 수와 관계없이 바로 끝납니다. 기존 table 5개의 row 는 서버를 시작한 후 worker 가 최신 순으로 나눠 복사하고, 복사가 끝나기 전에는 오래된 history 가 조회에서 빠집니다.

| 항목 | 규칙 |
|---|---|
| partition | `created_at` 의 월 단위. primary key 는 `(created_at, id)`. worker 가 다음 달 partition 을 미리 만듦 |
| 자동 삭제 | 기본은 꺼짐. 켠 경우 마지막 `updated_at` 이 보존 기간을 지난 partition 전체를 삭제 |
| 복사 | `created_at` 이 최근 180일인 row(설정으로 줄이거나 끔). 10,000 row 마다 커밋하고 위치를 기록해 이어서 진행. 다시 실행해도 중복 없음 |
| 값 | 기존 `lifecycle` 기록과 replica(기존 route)의 `health` 분류 기록을 `state` 로 복사하고 기존 id 를 유지. `health` 분류는 처리한 handler 의 구분이고 `from_status` 와 `to_status` 는 route 의 lifecycle status 이며 health 값은 담지 않음. 소문자로 변경하고 아래 표로 변환. 요청자는 추정하지 않음. replica(기존 route)의 `sub_status` 는 복사하지 않고 `phase` 를 그대로 옮김 |
| 건너뛰는 row | sync 기록, scaling 분류, 선언에 없는 값(`ERROR`, `PREEMPTED`, `SCALING` 등), 변환한 이전과 이후 상태가 같은 성공 row, replica 의 `health` 분류 중 이전과 이후 상태가 같은 row(health check 의 `running` → `running`). 건너뛴 수를 로그에 남김 |
| 정렬 | `created_at`, `id`. 26.9 이전의 id 는 UUIDv4 |
| 이후의 변경 | nullable column 이나 상수 기본값 column 만 추가. 기존 row 를 update 하는 migration 은 두지 않음 |

| 기존 값 | 새 값 |
|---|---|
| session 의 `SCHEDULED`, `PULLING`, `PREPARED` | `preparing` |
| session 의 `DEPRIORITIZING` / `RESCHEDULING` | `pending` / `stopping` |
| deployment 의 `destroying`, `destroyed` | `terminating`, `terminated` |
| replica group 의 `rolling`, `stable`, `draining`, `drained` | `deploying`, `ready`, `terminating`, `terminated` |
| replica(기존 route)의 `provisioning` / `failed_to_start` | `creating` / `terminated`, 결과 `failure` 와 시작 실패 에러 코드 |

기각한 대안: 전환 migration 안에서 한 번에 복사. 멈추는 시간이 row 수에 비례합니다.

## 영향

- 성능: 상태 update 마다 같은 트랜잭션에 history insert 가 추가됩니다.
- index: 기본 목록과 row 가 적은 상태는 부분 index 로 조회합니다.
- 운영자: 전환 후 복사가 끝나기 전에는 오래된 history 가 조회에서 빠집니다.

## 구현 순서

1. 상태 column 과 전이 기록: `transition_history` 와 store 의 전이 함수
2. 기존 history 이전: 최근 180일을 worker 가 나눠 복사
3. 기존 table 삭제: 복사를 확인한 다음 릴리스

## 참고

- [BEP-1084](BEP-1084-v2-architecture.ko.md): 요청, 상태, 관측의 구분
- [BEP-1086 동작](BEP-1086/operations.ko.md): history 조회
- [BEP-1087 실행 구조](BEP-1087/execution.ko.md): 상태 전이와 reconciler 루프
- [BEP-1087 runtime](BEP-1087/runtime.ko.md): 관측 table 과 관측 history
