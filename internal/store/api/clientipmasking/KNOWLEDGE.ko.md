# client ip masking store

`domain/clientipmasking` 의 정책에 따른 client 주소의 가림 처리를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## client 주소는 가린 값으로 저장한다

- 종류 column 에 unique key 가 있는 table(`client_ip_masking_policies.target_type`)의 두 번째 create 는 `db.TranslateError` 로 Conflict 가 된다.
- 정책의 동작은 조립의 `pipeline.Env` 로 실행하고, `NewAuditMasker` 는 `Env` 를 받지 않습니다.
- audit writer 와 login history 를 기록하는 store 는 같은 트랜잭션 안에서 masking 정책을 읽어 `client_ip` 를 마스킹한 값으로 기록한다(`clientipmasking.MaskWrite`). audit writer 는 조립이 `audit.New` 에 넣는 `audit.Masker`(`clientipmaskingstore.AuditMasker`)로 정책을 읽으므로, `store/api/audit` 은 엔티티 domain 을 import 하지 않는다. 검색도 읽는 트랜잭션 안에서 같은 정책으로 주소를 다시 마스킹하므로, 정책을 더 엄격하게 변경한 경우에만 이미 저장된 기록에도 적용된다.
