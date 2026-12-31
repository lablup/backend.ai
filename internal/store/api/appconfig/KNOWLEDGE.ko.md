# app config store

app config 의 entity 셋을 담은 package 입니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## app config 의 entity 는 package 하나를 같이 쓴다

- app config 의 세 entity 는 한 package 를 공유한다(`store/api/appconfig`, `domain/appconfig`): definition, allow list item, fragment. store 타입은 entity 마다 하나다.
- 이름으로 fragment 를 생성할 때 definition 이 없으면 요청 본문의 참조가 틀린 것이므로 `InvalidInput`(400)이다. 행 없음이 `NotFound` 가 되지 않도록 조회는 `:many` 이다.
- allow list item 을 없는 definition id 로 생성하면 외래 키 위반이 `InvalidInput`(400)이 된다.
- allow list item 이 없는 definition 의 fragment 생성은 `InvalidInput` 과 메시지로 답한다.
- app config 의 병합 읽기(`ReadMerged`)는 `pipeline.Read` 로 요청자의 user scope 안에서 gate 를 묻고 standby 에서 읽는다. 로그인 없는 읽기(`ReadPublic`)는 `pipeline.ReadPublic` 의 `PublicReader` 를 직접 구현한다. public row 는 scope id 가 NULL 이라 `PublicSearch` 의 문장(scope id 가 public singleton)이 맞지 않아서, public fragment 만 읽는 병합 조회를 쓴다.
