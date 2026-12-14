---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-15
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Metrics

## Goals

A user reads the metrics of the sessions and nodes they may see by scope, and auto scaling and the idle checker read the same metrics.

| Goal | Current state | Completion criterion | Related issue |
|---|---|---|---|
| Metric reads by scope | Only superadmin and monitor can run a preset (`services/prometheus_query_preset/processors.py` of main) | Only the metrics of a project with session READ are returned | (issue pending) |
| Common labels | Container and model service metrics have different label names (`agent/metrics/metric.py` of main) | Both are read by the same labels | (issue pending) |
| Kubernetes session metrics | Nothing collects them per session (`internal/`) | Read by the same metric names as on bare metal | (issue pending) |
| Metric-based auto scaling | Three kinds of source, two of them read Valkey (`metric_source` of `migrations/0001_initial_schema.sql`) | One metric preset is read by deployment id | (issue pending) |

## Non-goals

- Storing dashboards and panels, and their screens
- Usage for billing and fair share: it is computed from allocated resources, not from metrics.
- How an accelerator plugin reads a value: BEP-1091 covers it.
- Registration and the report format of the node agent: BEP-1089 covers them.
- Long-term retention and redundancy of the metric store

## Design

### Metric preset and reads by scope

![Reading a metric preset by scope](BEP-1097/scope-read.svg)

A metric preset is a PromQL template an administrator stores, and it has a target (`target_type`): a session (`session`) or a node (`agent`). The server checks the permission on the scope, parses the PromQL and adds the label of that scope to every series selector; a PromQL it cannot parse is not run. An instant read and a range read use the same preset and differ only in the time range of the request.

| Scope | Permission for a session metric | Permission for a node metric |
|---|---|---|
| session, deployment | READ of that session or deployment | Not readable |
| user, project, domain | session READ in that scope | Not readable |
| agent | session READ in that agent scope | READ of that agent |
| resource group | session READ in that resource group scope | agent READ in that resource group scope |
| global | Global session READ | Global agent READ |

| Item | Rule |
|---|---|
| Name | Replaces the Prometheus query preset of main. The name does not contain the kind of store |
| Preset without a target | Global reads only. For metrics without the labels (PostgreSQL and others) |
| Existing matchers | Kept, and the condition is added. Naming the id of another scope gives an empty result |
| Result of a node metric | The labels of the session, kernel, user and others are removed |
| Shared session | Read by the session id. A user or project read contains only those of the original owner |

Rejected: checking the READ of the scope itself. The default role project_member has project READ and no session READ, so a member would see the session metrics of other members.

Rejected: a table that links scope types to metrics (BEP-1056). The target of the metric decides the readable scopes, so there is no separate value to store.

### Metric labels

![Where the labels are attached](BEP-1097/labels.svg)

A session metric has the ids of the domain, project, resource group, user, deployment, session, kernel and agent, and a node metric has the ids of the agent and resource group. The label name is fixed as `backendai_<kind>_id` in the server code. The worker sets the values when it creates the kernel.

| Item | Rule |
|---|---|
| Value | Ids only. A name that can change is not used |
| Session without a deployment | `undefined` |
| A container exposes the same label | The value attached to the scrape target is used (`honor_labels: false`) |
| `backendai_` metrics of a user container | Dropped at scrape time, so they cannot pose as system metrics |
| Kubernetes | The values are Pod labels and become metric labels at scrape time. The agent is read from the Node label |
| Replica Pod on Kubernetes | The cluster gateway adds the session and kernel after the Pod registers. `undefined` until then |

Rejected: joining another metric at query time instead of adding labels to the existing metrics. The original metric has no label, so the server cannot add the condition.

### Collection

![Collection paths of the metrics](BEP-1097/collect.svg)

Prometheus scrapes the targets periodically, and the Manager only provides the list of targets and their labels through service discovery. A site behind NAT and a remote cluster each have one Prometheus agent that sends to the central store (remote write). No session has a metrics sidecar.

| Metric | Bare metal | Kubernetes |
|---|---|---|
| CPU and memory of a session | node agent | One OpenTelemetry Collector per node reads the kubelet |
| GPU of a session | node agent | The per-Pod values of dcgm-exporter are converted to session metrics |
| Model service | The metrics address of the app is scraped directly | Same |
| Node | Device metrics of the node agent, node-exporter | node-exporter, dcgm-exporter |

| Component | Installation | When missing |
|---|---|---|
| Metrics of the node agent | Part of the product | Not applicable |
| Collector, dcgm-exporter | In the chart and can be turned off. An existing dcgm-exporter can be used | The result of those metrics is empty |
| node-exporter | Optional | The OS metrics of the node are empty |

Rejected: a sidecar per session. One process per node can read every container, while a sidecar uses resources in each session and needs extra device permission to read the GPU.

### Store and the features that use metrics

![Features that use metrics](BEP-1097/consumers.svg)

Metrics are only in a store that provides the Prometheus query API (`/api/v1/query`, `/api/v1/query_range`) and are not stored in the Manager DB. The store is installed with the product by default, and an existing store is set by its address. Sessions and deployments work without a store.

| Feature | Read | Without a store or a result |
|---|---|---|
| Metric read, utilization screen | Instant or range | An error without a store, an empty list without a result |
| Auto scaling | Instant read of the metric preset of the rule by deployment id | No decision. The replica count stays |
| Utilization idle checker | Instant read of the metric preset by session id | No decision. The session is not terminated |

Rejected: also storing the current utilization in Valkey (main). v2 has no Valkey (BEP-1084), and the same value would be kept in two places.

## Impact

- API: `prometheus-query-presets` becomes `metric-presets`.
- Auto scaling: the `KERNEL` and `INFERENCE_FRAMEWORK` sources and the metric name input are removed.
- Migration: `KERNEL` rules on CPU, memory and GPU move to default presets and keep their thresholds.
- Migration: the other rules are not moved, and their deployment and metric name are logged.
- Labels: dashboards and templates that use the previous label names must change to the new names.
- Operators: without a store, the current utilization is not available either.
- Permission: the Collector needs the cluster-wide read permission on `nodes/stats`.

## Implementation order

1. Metric preset: the API and table under the new name, and the target of a metric
2. Reads by scope: the permission check, adding the labels, and the reads of auto scaling
3. Bare-metal collection: the labels of the node agent, service discovery
4. Kubernetes collection: the Collector, the conversion of GPU metrics, the chart

## References

- [BEP-1050](BEP-1050-prometheus-query-preset-system.md): superseded by this BEP
- [BEP-1056](BEP-1056-scope-linked-metric-catalog.md): superseded by this BEP
- [BEP-1084](BEP-1084-v2-architecture.md): components and the transport of metrics
- [BEP-1086 aggregate](BEP-1086/aggregate.md): permission of aggregates by scope
- [BEP-1089](BEP-1089-v2-agent-contract.md): registration and reports of the node agent
- [BEP-1091](BEP-1091-v2-accelerator-plugins.md): accelerator plugins
