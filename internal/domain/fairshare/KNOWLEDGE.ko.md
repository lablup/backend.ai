# fair share 와 usage bucket 의 결정

fair share 는 대상을 사용한 자원으로 가중하고 usage bucket 은 그 사용량을 담는다. 이 문서는 조회, 정렬, 집계, worker routine 의 결정이다.

## fair share 와 usage bucket

| 결정 | 정해 둔 곳 |
|---|---|
| fair share 의 scoped search 는 대상 전체(`ready` 인 domain, 삭제되지 않은 project, user 와 project 의 member 쌍)를 자원 그룹의 저장된 row 와 합쳐 읽는다. 검색 틀은 대상 table 에서 join 하지 못해 filter, 정렬, page 를 Go(`fairshare.Select*`)에서 한다. cross join 이 대상 전체를 읽은 뒤 page 를 자르므로 대상이 늘수록 읽는 양이 늘어난다. member 쌍은 `entity_memberships`, `virtual_entities`, `scope_bindings` 에서 구한다 | `internal/domain/fairshare/select.go` |
| usage bucket 의 field row 는 자원 그룹으로 가는 FK 가 없다. purge 된 자원 그룹의 row 는 전역 READ 로만 읽고, bulk 와 node 읽기의 gate 는 소유 자원 그룹이다 | `internal/store/api/usagebucket` |
| usage bucket 의 `period_start` 정렬은 세 table 의 `(period_start, id)` index 가 처리하고, usage bucket 테스트는 `searchtest.CheckOrderIndexes` 로 order map 전체를 검사한다 | `internal/store/api/usagebucket/store_test.go` |
| 검색 틀의 aggregate 는 Spec table 의 column 만 잰다. 자식 table(slot table 의 사용량)을 재는 usage bucket aggregate 는 `GROUPING SETS` 문장을 직접 만든다 | `internal/store/api/usagebucket/aggregate.go`, `internal/store/api/search/aggregate.go` |
| worker 는 observation 과 calculation 을 lease `fair-share-observe`(1분), `fair-share-calculate`(5분)의 routine 으로 등록하고, 주기는 `-fair-share-observe-interval`, `-fair-share-calculate-interval` 로 정한다. calculation 은 `scheduling_rank` 와 factor 를 기록하고, 이 값은 API 의 fair share 조회가 읽는다. worker 의 session 스케줄링은 이 값을 읽지 않으므로 routine 을 켜도 스케줄링 순서는 바뀌지 않는다 | `internal/worker/app/jobs.go`, `internal/worker/machines/fairshare` |
| BEP-1026 은 batch scheduler trigger 에서 관측한다. routine 은 1분마다 관측해 지연을 slice 하나 안으로 두고, 한 번도 관측하지 않은 kernel 의 공백은 profile 의 lookback 까지 한 pass 에 하루치 slice 씩 모두 채운다 | `internal/domain/fairshare/observe.go`, `internal/worker/machines/fairshare` |
| 세션 없이 실행되는 replica 는 kernel 과 같은 계산으로 기록하고 deployment 의 owner(replica session 의 user)에게 부과한다. 세션으로 실행되는 replica 는 kernel 로 기록하므로 한 번만 센다 | `internal/domain/fairshare/observe.go`, `internal/store/worker/fairshare` |

