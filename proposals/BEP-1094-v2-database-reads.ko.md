# v2 DB 읽기 위치

## 목표

v2 api 가 지연을 허용하는 조회를 standby 에서 실행하고, 사용자가 자신의 쓰기를 다음 조회에서 봅니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| standby 연결 | pool 하나만 있음(`internal/store/postgres/postgres.go`) | standby 설정 유무와 관계없이 모든 동작이 응답 | BAI-2110 |
| 동작별 읽기 위치 | 읽기 위치 선언이 없음(`internal/store/postgres`) | 선언하지 않은 동작은 primary 에서 실행 | BAI-2110 |
| 쓰기 후 읽기 | 쓰기 위치 기록이 없음(`migrations/0001_initial_schema.sql`) | 쓰기 직후의 목록에 변경이 보임 | BAI-2110 |
| standby 의 권한 판정 | standby 조회가 없음(`internal/store/postgres/rbac`) | 권한 LSN 을 재생하지 않은 standby 를 사용하지 않음 | BAI-2110 |
| standby 장애 | standby 연결이 없음(`internal/store/postgres/postgres.go`) | standby 가 멈춰도 일반 조회가 응답 | BAI-2110 |

## 목표가 아닌 것

- worker 의 깨우기, 주기적 확인: BEP-1087 에서 다룹니다.
- 상태 변경 조회(polling): BEP-1086 에서 다룹니다.
- 자격 증명의 형식과 만료: BEP-1093 에서 다룹니다.
- primary 전환(failover) 구성, 복제 설정값, 백업: 설치 문서에서 다룹니다.
- worker 가 변경한 상태의 쓰기 후 읽기: 다루지 않습니다.
- standby 여러 대의 부하 분산 방식: 다루지 않습니다.

## 설계

### 동작별 읽기 위치

![동작별 읽기 위치](BEP-1094/targets.ko.svg)

store 의 동작이 읽기 위치를 선언하고 기본값은 primary 입니다. 한 요청의 부모와 자식 조회는 같은 서버에서 실행합니다.

| 동작 | 읽기 위치 |
|---|---|
| 쓰기, 쓰기 안의 조회, 인증, 파일 토큰 발급, 앱 접속 | primary |
| 단건 조회, `node`, `nodes` | primary |
| worker 의 모든 쿼리, LISTEN | primary |
| 상태 polling 조회 | standby, 사용자 LSN 과 권한 LSN 비교 |
| history, 감사 기록, 로그인 이력, 사용량과 기간 통계, export, dashboard 개수 | standby, 권한 LSN 만 비교 |
| 공개 app config, 세션 생성 화면의 이미지 목록, model store 목록 | standby |
| 그 밖의 admin, scope 목록 | 처음에는 primary, 쓰기 후 읽기를 구현한 후 standby |

기각한 대안: 모든 조회를 standby 로 보내는 방식. 세션 생성 화면은 방금 만든 폴더를 찾지 못하면 선택에서 제외합니다.

### 쓰기 후 읽기

![쓰기 위치의 기록과 비교](BEP-1094/lsn.ko.svg)

쓰기가 커밋된 후 응답 전에 WAL 위치(LSN)를 기록하고, 인증 쿼리가 두 LSN 을 함께 읽어 standby 의 재생 위치와 비교합니다. LSN 을 기록하지 못해도 쓰기 요청은 성공하고 로그를 남깁니다.

| LSN | 기록하는 쓰기 | row |
|---|---|---|
| 사용자 LSN | 요청한 사용자의 모든 쓰기와 로그인 | 사용자마다 하나, `users` 와 다른 table |
| 권한 LSN | 역할, 소속, 공유, 소유권 이전의 변경. 엔티티 생성은 제외 | 전체에 하나 |

| 항목 | 규칙 |
|---|---|
| 기록 값 | 저장된 값보다 큰 경우만 변경 |
| standby 의 재생 위치 | api 가 서버마다 주기적으로 읽음. 오래된 값은 primary 조회로 이어짐 |
| 비교 | 두 LSN 을 모두 재생한 경우만 standby. 권한 LSN 만 비교하는 조회는 권한 LSN 을 재생한 경우만 standby. 그 밖은 아래 지연과 장애의 처리를 따름 |
| 권한 LSN 만 비교하는 조회 | 사용자 LSN 을 보지 않음. 자기 쓰기의 결과는 응답으로 받고, 이 조회의 데이터는 짧게 늦어도 됨. 상태 polling 은 두 LSN 을 비교함. 권한 판정은 standby 트랜잭션에서 하므로 권한 LSN 은 반드시 비교함 |
| 제외 | 토큰 사용 시각, 세션 연장은 사용자 LSN 을 기록하지 않음 |

기각한 대안: 쓰기 후 10초 동안 primary 조회. 지연이 10초를 넘으면 옛 값을 읽고, 지연이 짧은 때도 primary 를 사용합니다.

### 권한 판정의 스냅숏

![요청 하나의 인증과 권한 판정](BEP-1094/read-routing.ko.svg)

인증은 항상 primary 에서 하고, 권한 판정은 데이터와 같은 서버의 같은 트랜잭션에서 합니다. standby 조회는 `REPEATABLE READ READ ONLY` 트랜잭션으로 판정과 데이터를 한 스냅숏에서 읽습니다.

| 요청 | 권한 판정 |
|---|---|
| 쓰기 | 쓰기와 같은 primary 트랜잭션 |
| primary 조회 | 조회와 같은 primary 트랜잭션 |
| standby 조회 | 조회와 같은 standby 트랜잭션 |

기각한 대안: 판정은 primary, 데이터는 standby. 판정과 데이터의 시점이 달라집니다.

### standby 지연과 장애

![standby 지연과 장애의 처리](BEP-1094/failure.ko.svg)

standby URL 은 선택 설정이고, 없는 설치는 모든 동작을 primary 에서 실행합니다. 지연은 primary 의 `pg_stat_replication.replay_lag` 로 판정하고, 이를 읽는 계정에 `pg_monitor` 권한이 필요합니다. 권한이 없으면 standby 를 쓰지 않고 경고를 남깁니다.

| 상황 | 일반 조회 | 기간 통계, export |
|---|---|---|
| 비교하는 LSN 을 재생하지 않음 | primary | 한도(5초)까지 기다린 후 오류로 응답 |
| 지연이 한도(5초)를 넘음 | primary | 오류로 응답 |
| standby 에 연결할 수 없음 | primary | 오류로 응답 |
| standby 가 쿼리를 취소함 | primary 에서 한 번 재시도 | 오류로 응답 |
| primary 전환 후 | 재생 위치를 버리고 새로 읽을 때까지 primary | 오류로 응답 |

## 영향

- 권한: 권한 변경의 커밋과 LSN 기록 사이에는 옛 권한으로 조회할 수 있습니다.
- 권한: 권한 LSN 을 기록하지 못하면 지연 한도까지 옛 권한으로 조회할 수 있습니다.
- 성능: 쓰기 요청마다 LSN 기록 하나가 추가됩니다.
- BEP-1085: store 의 동작에 읽기 위치 선언과 standby pool 을 추가합니다.

## 구현 순서

1. standby 연결: 선택 설정, 지연과 장애 처리가 동작
2. 쓰기 후 읽기: 두 LSN 을 기록하고 history, 통계, 공개 목록을 standby 에서 조회
3. 목록: admin, scope 목록을 standby 에서 조회

## 참고

- [BEP-1085 DB 접근](BEP-1085/db-api.ko.md): 쿼리 방식, 트랜잭션
- [BEP-1086 인증 틀](BEP-1086/auth.ko.md): 동작 모양별 권한 판정
- [BEP-1087 실행 구조](BEP-1087/execution.ko.md): worker 의 LISTEN
- [BEP-1093](BEP-1093-v2-credentials.ko.md): 로그인 세션, 토큰, 대리 실행
