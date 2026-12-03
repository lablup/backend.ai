<!-- context-for-ai
type: detail-doc
parent: BEP-1088 (v2 Extension Points)
scope: the v2 kind or removal for each entry point group of main
depends-on: [mechanisms.md]
-->

# BEP-1088: Entry point mapping

## Design

### v2 mapping of the main groups

![v2 mapping of entry point groups](ext-entrypoints.svg)

Main finds the entry point groups declared in `BUILD` (`backendai_<name>_v<number>`) with `importlib.metadata` and loads them. v2 does not use this loading, so each group maps to one kind or to removal.

| Main group (Manager side) | v2 |
|---|---|
| Authentication events of `backendai_hook_v20` (`totp`, `openid`) | Authentication kind, built-in Go |
| `auth_keypair` of `backendai_hook_v20` | Removed, v2 does not accept keypair HMAC (BEP-1084) |
| Session creation and activation events of `backendai_hook_v20`, and `backendai_event_dispatcher_v20` | Event, notification kind, webhook |
| Heartbeat event of `backendai_hook_v20` | Removed; it is not a state transition, so check it with metrics |
| `backendai_webapp_v20` | Removed, authentication paths move to handlers of the Manager api |
| `backendai_stats_monitor_v20`, `backendai_error_monitor_v20` | Removed, metrics are collected by Prometheus (BEP-1084) |
| `backendai_network_manager_v1` | Removed, address space allocation is a service of the worker (BEP-1079) |

| Main group (node agent, Storage Proxy side) | v2 |
|---|---|
| `backendai_accelerator_v21` | Accelerator kind (BEP-1091) |
| `backendai_network_agent_v1` | Network kind, built-in Go of the node agent |
| `backendai_storage_v10` | Storage backend kind |
| `backendai_storage_artifact_verifier_v1` | Artifact verifier kind |
| `backendai_metadata_app_v20` | Removed, it is a built-in endpoint of the node agent, not a plugin |
| `backendai_storage_manager_webapp_v10`, `backendai_storage_client_webapp_v10` | Removed |
| `backendai_krunner_v10`, `backendai_cli_v10` | Removed, replaced by the kernel entrypoint and the Go CLI |

The kinds include the agent selector, which has no entry point and is built into the code in main as well.

## References

- `src/ai/backend/plugin/entrypoint.py`: entry point discovery of main
- `python_distribution(entry_points=...)` in `BUILD`: group declarations
