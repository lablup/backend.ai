---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-02
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

<!-- context-for-ai
type: master-bep
scope: per-kind mechanisms, assembly, configuration, deployment and main entry point mapping of v2 extension points (plugins)
detail-docs: [mechanisms.md, webhook.md, entrypoints.md]
key-constraints: [assembled in app without init() registration or a DI library, WASM is a pilot for decision-only kinds, the accelerator interface is BEP-1091]
phases: 3
-->

# v2 Extension Points

## Goals

Each v2 plugin kind has a defined way to attach, operators deploy plugins through the config file (`config`), and the DB decides the entity extension selection and its values.

| Goal | Current | Done when | Issue |
|---|---|---|---|
| Per-kind mechanism and assembly | No code attaches plugins (`internal/` has only `doc.go`, `dbtest`, `example`) | `app` puts implementations into the per-kind registry and assembles them, with no `init()` registration | BAI-1726 |
| go-plugin subprocess | No code starts plugin processes (`internal/` has only `doc.go`, `dbtest`, `example`) | A plugin binary with a matching checksum starts, and startup stops when the protocol number differs | BAI-1726 |
| HTTP webhook calls | No code calls webhooks (`internal/` has only `doc.go`, `dbtest`, `example`) | Calls follow the timeout and failure policy, and the signature is verified | BAI-1726 |
| Main entry point mapping | v2 has no counterpart for the entry point groups (`cmd/` has only `doc.go`) | Every group maps to one v2 kind or to removal | BAI-1726 |

## Non-goals

- The accelerator plugin interface, CDI and DRA: covered by BEP-1091.
- The volume backend interface of the Storage Proxy: covered by a v2 Storage Proxy BEP to be added later.
- Layers, `app` assembly and the forbidden list: covered by BEP-1085.
- Authentication contracts: tokens and cookie sessions are in BEP-1084 and BEP-1086, SSO and TOTP in BEP-1101.
- Official WASM support: handled after the pilot result.
- Migration of plugins that external customers use: handled after the usage is confirmed.

## Document list

| Document | Content |
|---|---|
| [Contracts per mechanism](./BEP-1088/mechanisms.md) | Isolation, invocation, deployment and versioning of the four mechanisms |
| [Webhook policy](./BEP-1088/webhook.md) | Timeout, failure policy, signature and retry |
| [Entry point mapping](./BEP-1088/entrypoints.md) | The v2 kind or removal for each group in main |

## Design

### Mechanism per kind

![Mechanism per extension point kind](BEP-1088/ext-kinds.svg)

Each kind chooses among built-in Go, a go-plugin subprocess and an HTTP webhook, and WASM is tried as a pilot in the kinds that only make decisions. The interface the host calls is defined in Go in the consuming package, and every mechanism implements the same interface.

| Kind | Mechanism | Reason |
|---|---|---|
| Authentication | Built-in Go (OIDC, TOTP, personal token), webhook for an external authentication service | Path called at login and token checks |
| Accelerator | Built-in Go, go-plugin for vendors | Accesses the devices and drivers of the node (BEP-1091) |
| Network | Built-in Go (overlay, host), go-plugin if needed | Manipulates the container network, called per session |
| Scheduler, agent selector | Built-in Go strategies, WASM pilot | Decides only, from an in-memory snapshot |
| Storage backend | Built-in Go, go-plugin for external ones | Accesses the filesystem and quota |
| Event, notification | Webhook | Sends to an external service and does not use the result |
| Artifact verifier | Built-in Go, WASM pilot | Decides only, from the file content |

### Assembly and configuration

![Plugin assembly](BEP-1088/ext-assembly.svg)

`app` builds built-in implementations through their constructors, loads plugins from the executables in `config` and puts both into the per-kind registry, without `init()` registration or a DI library (BEP-1085). The DB and the API decide the entity extension each entity row selects and its values (`settings`, BEP-1096). `config` is the component's config file, holds only values that must not change at runtime, and etcd is not used.

| Item | Where |
|---|---|
| The list and order of node-bound implementations (accelerator) | `config` |
| The default network driver | `network_driver` of the resource group (set through the API; none creates no network). Only the format of the name is checked, and the current Kubernetes runtime does not look at the driver |
| `dir` | `config`. The directory where go-plugin binaries and WASM files are found |
| `sha256` | `config`. The expected checksum of each go-plugin binary |
| The entity extension name of an entity row | DB (BEP-1096) |
| Entity extension values (including webhook `url`, `timeout`, `failure_policy`) | `settings` in the DB, secrets in `secret` (BEP-1096) |

Rejected: each implementation registers itself with `init()`. BEP-1085 forbids it, and `app` cannot see which implementations are enabled.

## Impact

- Operators: plugin files go in `dir`, checksums in `config`, and entity extensions and their values in the API.
- Python plugins of main: they are not loaded as they are in v2, and a mapping is defined for each entry point group.
- Accelerator plugins (BEP-1091) and the Storage Proxy: follow the mechanisms and version rules of this BEP.

## Implementation Order

1. Assembly and kind interfaces: `app` puts built-in implementations into the registry (issue TBD)
2. go-plugin loader and webhook caller: checksum and protocol number checks, timeout and failure policy work (issue TBD)
3. WASM pilot: load one agent selector as a `.wasm` file (issue TBD)

## References

- BEP-1084 v2 Architecture
- BEP-1085 v2 Go Code Structure
- BEP-1091 v2 Accelerator Plugins
- BEP-1096 v2 Entity Extensions
- Caddy `xcaddy`, CoreDNS `plugin.cfg`, OpenTelemetry `ocb`: precedents for compile-time inclusion
- HashiCorp go-plugin: precedent for the subprocess mechanism
- Kubernetes admission webhook, Envoy ext_authz: precedents for the webhook policy
- wazero, Extism, proxy-wasm, OPA WASM: precedents for WASM
- kube-scheduler-wasm-extension: precedent for scheduler extension
