<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: 엔티티 상태 변경의 조회(polling), 읽기 위치, 조회 주기
depends-on: []
-->

# BEP-1086: 상태 변경 조회

## 설계

### 상태 변경 조회

v2 는 GQL subscription 과 SSE 를 두지 않고, 화면은 client 가 기존 query(`nodes(ids)`, bulk get, search)를 polling 해 상태 변경을 받습니다. 상태만 필요한 화면은 상태 필드(`desired_state`, `state`)만 골라 조회하고, 상태 전용 동작은 두지 않습니다. 서버는 구독 상태, 이벤트 row, api 의 LISTEN 을 두지 않습니다.

| 항목 | 규칙 |
|---|---|
| 조회 주기(client 권장) | 전이 중(`desired_state` 가 있거나 `state` 가 전이 중)이면 1~2초, 안정되면 30초, 탭이 보이지 않으면 멈춤 |
| 읽기 위치 | standby. 사용자 LSN 과 권한 LSN 을 모두 비교(`ReadStandby`, BEP-1094) |
| 권한 | 일반 query 와 같은 gate 로 요청마다 확인함 |
| 읽기 위치의 이유 | 자기 요청 직후 standby 가 재생하기 전이면 화면이 요청 전 값으로 되돌아가 보임 |
| 짧은 전이 | 한 주기 안에 지나간 상태는 받지 못함. 전체 전이는 history 조회 |
| legacy 대체 | `artifactStatusChanged`, `artifactImportProgressUpdated`, `replicaStatusChanged`, `schedulingEventsBySession`, `backgroundTaskEvents`, `deploymentStatusChanged` 와 백그라운드 작업 진행률 SSE 는 polling 으로 대신함 |
| 쓰지 않음 | MQ, Valkey, etcd, 이벤트 row |

### 기각한 대안

| 대안 | 기각 이유 |
|---|---|
| 서버 polling 구독 | standby 를 1초마다 읽어 구독 id 를 묶고 바뀐 id 만 변경 이벤트로 보내는 방식. 반영 시간이 client polling 과 비슷하고, SSE 연결 관리, 변경 비교 메모리, 최대 유지 시간, 사용자당 상한, 다시 연결 처리의 구현 비용이 큼. 같은 항목을 지켜보는 client 가 많아지거나 1초 안쪽 반영이 필요해지면 다시 검토 |
| 전이마다 NOTIFY | 쓰기 트랜잭션 안의 NOTIFY 는 동시 64 쓰기의 처리량을 20,865 tps 에서 1,206 tps 로 낮춤(PostgreSQL 16.3). NOTIFY 를 낸 트랜잭션의 commit 이 DB 전체 lock 으로 직렬화됨. standby 에서는 LISTEN 할 수 없고, 연결이 끊긴 동안의 알림은 사라짐 |
| WAL 을 읽는 방식(logical decoding) | primary 의 replication slot 과 WAL 보존을 운영해야 함 |

참고: Hasura 의 live query 는 1초 주기 polling 으로 같은 쿼리의 구독을 묶어 read replica 에서 실행합니다.
