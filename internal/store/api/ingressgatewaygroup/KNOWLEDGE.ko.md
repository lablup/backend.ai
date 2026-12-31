# ingress gateway group store

ingress gateway group 의 relation 과 default 를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## gateway group 의 relation 은 group 을 잠근다

- ingress gateway group 을 사용할 수 있는 도메인, 프로젝트는 `entity_ingress_gateway_group_relations` 의 row 를 가지고 그 group 을 READ 로 govern 한다(관계의 scope binding). 연결과 해제는 group row 를 `FOR NO KEY UPDATE` 로 잠가 group 을 `FOR SHARE` 로 잡는 frontend 생성, 이동과 순서를 정한다. 해제는 이미 있는 frontend 를 두고 새 생성과 이동을 거부한다. 용도별 기본 group 은 고정 이름이 아니라 `is_default` 인 row 다. `kubernetes` ingress gateway 의 Gateway namespace 와 이름은 `ingress_gateways` 의 column 이고, 실행 환경 안에서 Gateway 하나는 ingress gateway 하나가 쓴다.
