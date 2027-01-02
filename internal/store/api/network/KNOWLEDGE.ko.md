# network store

network 의 column 을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## network 는 owner session 과 범위를 가진다

- `networks.owner_session_id` 는 `sqlc.yaml` override 로 `entity.SessionID` 타입이다. nullable 이라 포인터이다.
- `networks.allowed_scope` 는 `isolated`, `project` 이다(check 제약, 기본 `isolated`). `execution_environments.network_isolation` 은 `NOT NULL DEFAULT true` 이고 `gateway_namespace` 는 nullable 이며 빈 문자열이 아니다.
- Kubernetes 에서 `project` 는 그 프로젝트의 커널 Pod 와 replica Pod 가 네트워크의 Pod 에 연결하는 것을 허용합니다. replica Pod 는 어느 네트워크에도 속하지 않으므로 네트워크의 허용 범위로는 어떤 Pod 도 replica 에 연결하지 못합니다(`internal/runtime/kubernetes`).
