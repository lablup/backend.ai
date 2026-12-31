# store search

entity store 가 정렬과 filter field 를 선언할 때 `store/api/search` 의 요구 사항입니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## 정렬과 filter field 는 선언하고 검사한다

- 정렬 field 가 NULL 가능 컬럼이면 `search.NullableCol` 로 매핑합니다. `search.Col` 로 매핑하면 내림차순에서 NULL 행이 앞에 옵니다.
- store 테스트는 `searchtest.CheckOrderIndexes` 로 정렬 field 마다 index 를 확인하고 뺀 field 가 없습니다. 새 정렬 field 는 migration 으로 index 를 함께 추가합니다.
- store 는 생성자에서 만든 `search.FilterSpec` 에 필터 field 마다 column 을 선언하고, `FilterSpec` 이 And, Or, Not 을 포함한 필터를 `Cond` 로 변환합니다. 선언은 `searchtest.CheckFilterColumns` 가 DB 없이 검사합니다(`storagegroupstore`). 요청마다 다른 제한(관계 필터의 읽을 수 있는 id)을 받는 선언은 요청마다 만듭니다(`agentstore`).
- 이 검사는 케이스가 not 연산자(`NotEquals`)를 사용하는 경우에만 NULL 가능 column 의 잘못된 선언을 잡습니다. `Equals` 는 `Match` 와 `MatchNullable` 의 SQL 이 같습니다.
- entity store 테스트는 `export_test.go` 의 `SpecOf` 로 `searchtest.CheckOrderIndexes` 를 호출해 정렬 field 마다 index 가 있는지 확인합니다. 이 검사는 실행 계획만 읽으므로 함께 사용하는 읽기 전용 DB(`dbtest.ReadOnly`)에서도 실행하고, domain store 테스트가 그렇게 합니다.
