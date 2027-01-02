# store/api

여러 `store/api` 패키지에 걸친 배경이다. 규칙은 [AGENTS.md](AGENTS.md) 에 있고, 패키지 사이의 배치는 [store layout](../KNOWLEDGE.ko.md) 에 있다.

## 권한과 기록은 API 서버 store 가 맡는다

- `store/api/<entity>` 만 권한, 감사, 권한 graph, desired state history 를 호출한다. worker 에는 요청자와 권한 확인이 없다.
- 동작의 action name 은 `rbac.Operation.ActionName` 이다([domain/rbac](../../domain/rbac/AGENTS.md)).

## entity 의 쓰기는 Writer body 안의 row spec 이다

- create, update, purge 요청은 `Writer` 의 body 가 [`common/row`](../common/row/AGENTS.md) spec 을 실행해 graph 행과 history 를 쓴다.
- `store/api/domain` 이 이 구성이다.
- graph node 가 없는 catalog(metric preset 과 category)는 `row.Create` 없이 자기 query 의 `INSERT` 로 만든다.

## 모두에게 열린 catalog 는 gate 없이 읽는다

- owner, scope, permission type 이 없는 행은 권한 graph 로 정할 것이 없어 로그인한 사용자 모두가 읽는다.
- 표준 동작은 `standard.SignedInGet`, `SignedInBulkGet`, `SignedInSearch`(`PublicSearchable`)를 거친다.
- 이 함수들은 `pipeline.ReadSignedIn`, `ReadSignedInBulk` 를 호출한다. 권한 판단 없이 요청자가 있는 읽기는 이 둘이다.
- 표준 동작이 아닌 목록과 전역 값 읽기(`globalsettings`)는 `ReadSignedIn` 을 직접 호출한다.
- data source 이름 검색은 공개 column 만 가진 별도 타입을 읽는다.

## 관계 필터는 읽을 수 있는 관련 행만 센다

- 대상은 parent 가 소유하지 않는 행을 읽는 관계 필터다(resource group 의 session).
- scoped search 와, parent 하나의 READ 로 정하고 `searcher.Global` 로 읽는 검색(`SearchUsable`)에 해당한다.
- 필터가 그 관계를 쓰는 경우 body 는 관련 행의 id 를 모아 `Gate.Unrestricted`, `Gate.Bulk` 로 읽을 수 있는 것을 정하고 `Link.Where` 에 넣는다.
- 필터 구성은 [search](search/AGENTS.md) 가 정한다.
