# store standard 동작

`store/api/standard` 가 entity 의 공통 동작을 실행하는 방식입니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## standard 는 entity 의 공통 동작을 실행한다

- soft delete 가 없는 entity 는 `standard.Lifetime` 을 구현하지 않습니다.
- update 가 다른 entity 도 변경하는 entity 의 `Edit` 은 `pipeline.AuditTargeter` 를 구현하고, `standard.Update` 는 그 대상을 감사 항목에 추가합니다. 그 `Edit` 값은 update 한 번마다 만듭니다. 기본 표시를 옮기는 ingress gateway group 이 그렇습니다.
- 상태가 없는 entity 의 즉시 purge 는 `standard.PurgeNow`, `PartialBulkPurgeNow` 입니다. 자기 id 로 gate 를 결정하는 entity(`Ops().Purge`)만 씁니다. 소유자로 gate 를 결정하는 entity(entitylabel)는 쓰지 않습니다. entity 는 `Immediate`(`Rows` 에 `Lock`, `PurgeRow` 를 추가한 것)를 구현하고 `standard.Env.Graph` 를 채웁니다(비어 있으면 `Ops().Purge`, `PartialBulkPurge` 의 동작 이름을 가진 Internal 오류). `Lock` 은 `FOR UPDATE` 로 읽는 쿼리이므로 settings store 는 새로 만듭니다. `PurgeRow` 의 삭제 문은 `db.TranslateError(err, type, errcode.Purge)` 로 감싸야 FK 위반이 Conflict 가 됩니다. row 잠금, 삭제(`row.Purge`), graph teardown 이 한 트랜잭션이고 삭제한 row 를 반환합니다. gate 를 통과한 요청에서 없는 id 는 NotFound 이고, 권한 없는 사용자는 id 가 없어도 Forbidden 입니다. 전역 gate(`GlobalRequirement`)로 판정하는 id 있는 entity 의 update, purge 는 `standard.Update` 와 `standard.PurgeNow` 를 사용하지 못합니다. 둘은 id 의 `SingleRequirement` 를 사용하기 때문이고, 그 쓰기는 `pipeline.Writer` 를 직접 구현합니다.
- 자식 table 이 있는 entity 의 `Searchable` 이 `Filler`(`Fill(ctx, tx, items)`)도 구현하면 `GlobalSearch` 가 빈 page 가 아닐 때 한 page 의 항목으로 한 번 호출합니다. `Fill` 은 자식 row 를 한 번 읽어 항목에 채우고 항목의 순서와 개수를 변경하지 않습니다. Get, BulkGet, ReadNested 의 `Rows.Read` 는 `Fill` 을 호출하지 않으므로 스스로 자식을 채웁니다. 테스트 함수 안의 지역 `var _ standard.Filler[T] = ...` 로 구현을 단언합니다(package 수준 var 는 lint 규칙이 금지합니다).
- `Rows` 가 `BulkRows`(`ReadMany(ctx, tx, ids, op)`)도 구현하면 `standard.BulkGet` 은 요청의 id 를 한 번에 읽습니다. 돌려주지 않은 id 는 `Read` 로 읽어 단건과 같은 에러를 냅니다. 다른 `Rows` 는 id 마다 `Read` 합니다.
- standard 는 `Change` 가 `Changed` 이면 전이 기록을 쓰고, purge 요청이면 커밋 후 깨우기를 보냅니다. `Missing` 은 NotFound 입니다.
- standard 의 동작은 `store/api/standard` 에서 entity 패키지 없이 테스트용 table `widgets` 로 확인합니다(`widget_test.go`). `standard`, `pipeline`, `search` 의 테스트 파일이 entity 패키지를 import 하면 depguard 가 실패합니다.
- entity 는 `Rows`, `Lifetime`, `Edit`, `Searchable` 을 unexported 타입 하나로 구현하고, relation 은 검색용 `Searchable` 을 구현합니다. statement 는 entity 의 것이고 `standard` 가 `pipeline` 으로 실행합니다.
- `PurgeNow` 와 `PartialBulkPurgeNow` 는 전이 기록을 쓰지 않고 깨우기를 보내지 않습니다.
- `standard.Purge` 는 `desired_state` 를 변경한 경우 알리고 반복 요청은 알리지 않습니다. `PartialBulkPurge` 는 성공한 item 이 변경한 경우 한 번 알립니다. 깨우기는 `pipeline` 이 아니라 `standard` 가 보냅니다([wakeup](../../common/wakeup/AGENTS.md)).
- `bai` 분석기 `standardop` 는 store 의 다른 표준 동작을 호출하는 method, 다른 패키지의 타입에서 온 표준 동작, export 된 `*Store` 타입이 없는 entity store 패키지, 필요 없어진 예외도 실패시킵니다.
