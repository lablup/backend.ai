# network store

network 의 column 을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## network 는 owner session 과 범위를 가진다

- `networks.owner_session_id` 는 `sqlc.yaml` override 로 `entity.SessionID` 타입이다. nullable 이라 포인터이다.
- `networks.allowed_scope` 는 `isolated`, `project` 이다(check 제약, 기본 `isolated`). `execution_environments.network_isolation` 은 `NOT NULL DEFAULT true` 이고 `gateway_namespace` 는 nullable 이며 빈 문자열이 아니다.
