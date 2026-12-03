<!-- context-for-ai
type: detail-doc
parent: BEP-1088 (v2 확장 지점)
scope: main 의 entry point 그룹마다 v2 종류나 삭제
depends-on: [mechanisms.ko.md]
-->

# BEP-1088: entry point 대응

## 설계

### main 그룹의 v2 대응

![entry point 그룹의 v2 대응](ext-entrypoints.ko.svg)

main 은 `BUILD` 에 선언한 entry point 그룹(`backendai_<이름>_v<번호>`)을 `importlib.metadata` 로 찾아 로드합니다. v2 는 이 로드 방식을 쓰지 않으므로 그룹마다 종류 하나나 삭제로 대응합니다.

| main 그룹(Manager 쪽) | v2 |
|---|---|
| `backendai_hook_v20` 의 인증 이벤트(`totp`, `openid`) | 인증 종류, 내장 Go |
| `backendai_hook_v20` 의 `auth_keypair` | 삭제, v2 는 keypair HMAC 을 받지 않음(BEP-1084) |
| `backendai_hook_v20` 의 세션 생성, 활성화 이벤트와 `backendai_event_dispatcher_v20` | 이벤트, 알림 종류, webhook |
| `backendai_hook_v20` 의 heartbeat 이벤트 | 삭제, 상태 전이가 아니므로 지표로 확인 |
| `backendai_webapp_v20` | 삭제, 인증 경로는 Manager api 의 handler 로 옮김 |
| `backendai_stats_monitor_v20`, `backendai_error_monitor_v20` | 삭제, 지표는 Prometheus 수집(BEP-1084) |
| `backendai_network_manager_v1` | 삭제, 주소 공간 할당은 worker 의 service(BEP-1079) |

| main 그룹(node agent, Storage Proxy 쪽) | v2 |
|---|---|
| `backendai_accelerator_v21` | 가속기 종류(BEP-1091) |
| `backendai_network_agent_v1` | 네트워크 종류, node agent 의 내장 Go |
| `backendai_storage_v10` | storage backend 종류 |
| `backendai_storage_artifact_verifier_v1` | artifact verifier 종류 |
| `backendai_metadata_app_v20` | 삭제, plugin 이 아니라 node agent 의 내장 endpoint |
| `backendai_storage_manager_webapp_v10`, `backendai_storage_client_webapp_v10` | 삭제 |
| `backendai_krunner_v10`, `backendai_cli_v10` | 삭제, kernel entrypoint 와 Go CLI 가 대체 |

종류에는 entry point 가 없는 agent selector 가 포함되며, main 에서도 코드에 내장합니다.

## 참고

- `src/ai/backend/plugin/entrypoint.py`: main 의 entry point 탐색
- `BUILD` 의 `python_distribution(entry_points=...)`: 그룹 선언
