# store db

`store/common/db` 의 오류 변환입니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## 제약 위반에는 message 를 붙인다

- `db.TranslateErrorMsg` 는 write 의 foreign key 위반에 constraint 별 메시지를 붙이는 `db.TranslateError` 이다. create 와 update 가 어느 id 가 없는 row 를 참조하는지 알려 준다(로그인 방식 인스턴스는 project, domain, resource policy 에 사용한다). `errors_test.go` 가 직접 만든 `pgconn.PgError` 로 데이터베이스 없이 시험한다.
- `db.TranslateErrorMsgs` 는 not-null 위반에 column 의 message(`Messages.NotNull`, table 과 column 이름이 key)를 붙인다. 없는 기본값 행에서 값을 얻는 생성이 빠진 값을 이름으로 알린다.
- `db.TranslateError` 는 CHECK 이름의 접미사로 메시지를 붙인다: `_settings_object`, `_settings_size`, 그리고 `config` column(`data_sources.config`)의 `_config_object`, `_config_size`.
