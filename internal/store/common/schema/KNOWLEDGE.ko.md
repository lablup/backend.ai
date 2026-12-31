# store schema

생성한 table 의 column 상수와 id 타입을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## column 타입은 migration 과 sqlc.yaml 에서 온다

- `schema` 의 column 상수와 sqlc 의 id 타입은 migration 에서 만들어집니다. entity table 의 PK 는 UUID `id` 이고(정책 table 3개 제외), 그 id 를 참조하는 FK column 도 같은 entity 타입입니다(`sqlc.yaml`).
- `schema/table_hashes.txt` 에는 table 마다의 정의 hash, 전체 schema 의 hash, DB 함수가 읽는 table(정할 수 없으면 `*`)이 있습니다(`tools/dbschema`). table 하나에 대한 문장이 아니면 모든 값이 변경됩니다. 함수를 호출하지 않는 DML, `SET`, 임시 table 은 어느 값도 변경하지 않습니다. `public`, `pg_temp` 밖의 schema 에 table, view, 함수를 만들거나 변경하는 문장과, 임시 relation 이 영구 relation 과 같은 이름인 migration 은 생성이 실패합니다. trigger, DEFAULT, CHECK, 생성 column, index 가 table 을 읽는 함수를 호출하는 경우도 실패합니다. `SELECT INTO` 와, table 정의가 호출하는 함수의 이름 변경도 실패합니다. 이 파일을 import 하는 패키지는 없습니다.
- entity id 를 담은 column 은 `schema/tables.go` 에서 `sqlc.yaml` 의 override 에 따라 Go 타입 `entity.<Name>ID` 를 가진다. NULL 을 받는 column 은 그 포인터를 쓴다(`artifact_revisions.import_credential_id`).
- `sqlc.yaml` 의 column override 는 최상위 `overrides.go.overrides` 에 있습니다. 공유 설정에 두면 항목마다 전체 목록을 다시 펼쳐 sqlc 의 YAML alias 한도를 넘습니다.
- `sqlc.yaml` 은 storage, vfolder, artifact table 의 FK column 을 참조하는 table 의 entity 타입으로 정한다. `tools/dbschema` 가 검사한다.
