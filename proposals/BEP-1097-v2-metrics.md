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

Users query the metrics of the sessions and nodes they can see with PromQL, and auto scaling and the idle checker read metrics and logs through the same queries.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| PromQL metric query | Does not exist yet (`internal/domain/metricpreset/run.go`) | A query with the user's own PromQL returns only the metrics of sessions the user has session READ on | (no issue yet) |
| Common labels | Does not exist yet (`internal/runtime/`) | Bare-metal and Kubernetes metrics are queried with the same labels | (no issue yet) |
| Kubernetes session metrics | Nothing collects them per session (`internal/runtime/kubernetes/`) | Queried with the same metric names as bare-metal | (no issue yet) |
| Inference engine metrics | Nothing collects them (`internal/runtime/`) | vLLM and SGLang metrics are queried by deployment | (no issue yet) |
| Data source | Does not exist yet (`internal/manager/app/app.go`, `internal/worker/app/main.go`) | Metric and log stores are registered as data sources and selected per node | (no issue yet) |
| User charts | Does not exist yet (`api/graphql/metric_preset.graphqls`) | A user saves a PromQL chart and reads it from another device | (no issue yet) |
| Auto scaling and idle checker on metrics and logs | Does not exist yet (`migrations/0051_deployments.sql`, `migrations/0019_idle_checkers.sql`) | A rule queries one of session metrics, node metrics, session logs and node logs, and a condition with no result yet can be saved | (no issue yet) |

## Non-goals

- Dashboard layout and panel arrangement: handled in the WebUI.
- Usage for billing and fair share: computed from allocated resources, not from metrics.
- How accelerator plugins read values: BEP-1091.
- Registration and report format of the node agent: BEP-1089.
- Kubernetes metrics of non-NVIDIA accelerators
- How Kubernetes nodes map to agents: a follow-up BEP. The current mapping goes to the Node label.
- Combining PromQL across data sources: one query runs on one data source.

## Design

### PromQL query and scope

![Reading by scope with PromQL](BEP-1097/scope-read.svg)

Session metrics (`session_metric`) and node metrics (`agent_metric`) are dangling fields of session and agent and have no permission type (BEP-1102). Users send PromQL without registering it; the server checks READ on the parent entity, parses the PromQL, adds the scope labels to every series selector and sends only the re-serialized query to the store. A metric preset is a catalog entry for default charts and example queries, not an RBAC entity.

| Scope | Permission for session metrics | Permission for node metrics |
|---|---|---|
| session, deployment | READ on that session or deployment | Not queried |
| user, project, domain | Scope label with session READ on the whole scope, the session id list with READ on only some | Not queried |
| agent, resource group | superadmin, monitor | agent READ in that scope |
| global | superadmin, monitor | superadmin, monitor |

| Item | Rule |
|---|---|
| API | `scopedSessionMetric(scope: SessionMetricScope)`, `scopedAgentMetric(scope: AgentMetricScope)`, metric name lists `scopedSessionMetricNames`, `scopedAgentMetricNames`, lists of label values within the scope `scopedSessionMetricLabelValues`, `scopedAgentMetricLabelValues`. Input is PromQL, an instant or a range, and a data source. Global uses the `admin` prefix. REST has the same shape, such as `POST /v2/session-metrics/scoped/query`. Label value lists: Session metrics: `container_metric_name`, `value_type`. Node metrics: `gpu`, `UUID`, `modelName`, `device`, `mountpoint`. No `backendai_*` label. The label values API of the store gets the same matchers as a query in `match[]`. With no start it reads from one hour before the end; the range is limited as a query range and the list holds at most 10000 values |
| Rejected queries | A `backendai_*` matcher that differs from the scope, experimental functions, `label_replace` and `label_join` targeting `backendai_*` (a result would look like another session's). 400 |
| Added matchers | Added per series selector. Session metrics get `backendai_session_id!=""` in agent, resource group and global scopes only, so they are not added on top of the node series. Node metrics get the agent id in the agent scope, the resource group id and `backendai_agent_id!=""` in the resource group scope and `backendai_agent_id!=""` in the global scope, each plus `backendai_session_id=""` and `backendai_project_id=""`, so session and project series do not come back |
| Session id list | The cap is a server setting; above it, 400. The store's `extra_filters` limits it once more. It is not sent when the `query_url` of the data source holds `extra_filters` or `extra_filters[]` (the store takes the union of several, which would weaken the restriction of the address). A `query_url` with `match[]` or `match` rejects the name and label value lists (502), and an address whose query string does not parse is rejected at registration and configuration |
| Cost limits | Query range, step, range selector and subquery ranges, response size, and concurrent queries per user. The store limits run time, series count and sample count |
| Metric preset | Name, category, order, target, PromQL, unit, default chart flag. Managed by superadmin; authenticated users read the list. node-exporter presets for node CPU, memory, filesystem, disk and network are included by default, and the ids of default presets are fixed. A default chart shows only in scopes where its category's metrics are collected |
| User chart (`metric_chart`) | A field owned by the user who created it (BEP-1102). Target type, target id (all of that type if empty), source (`session_metric`, `agent_metric`; `agent_metric` for an agent or a resource group target only), name, PromQL, unit, order |

Rejected: run only registered metric presets (BEP-1050). Each combination such as `sum` or `histogram_quantile` needs a registration, and the preset becomes an RBAC entity whose permission overlaps the data's.

Rejected: judge by READ on the scope itself. The default role project_member has project READ and would see other members' session metrics.

Rejected: query session metrics with session READ in a resource group scope. A project role also applies to that resource group, so the user would see metrics of other projects that use the same resource group.

Rejected: a metric-only permission type (READ on `session_metric`, `agent_metric`). Default roles always grant READ on session or agent together with the metric READ, and dangling fields are judged in one way.

### Metric labels

![How labels are attached](BEP-1097/labels.svg)

Session metrics carry the ids of domain, project, resource group, user, deployment, session, kernel and agent; node metrics carry the agent and resource group ids (on Kubernetes from the `backend.ai/agent-id` and `backend.ai/resource-group-id` labels of the Node). Label names are fixed as `backendai_<kind>_id` and live in server code. The worker sets the values when it creates a kernel, and only the collecting side attaches them.

| Item | Rule |
|---|---|
| Values | Ids only, never names that can change. A session without a deployment gets `undefined` |
| A container exports the same label | The value attached to the scrape target wins (`honor_labels: false`). The container's value, `exported_backendai_*`, is deleted |
| Metrics received over OTLP | `backendai_*` on resources and data points is deleted, then attached from Pod labels. The Pod is matched only by the connection address |
| `backendai_` metrics from user containers | Dropped on collection, so they cannot pose as system metrics |
| Kubernetes | Values sit in Pod labels and are copied to metric labels through an allow list on collection. The agent, and the resource group of node metrics, come from the `backend.ai/agent-id` and `backend.ai/resource-group-id` labels that the worker writes on the Node during environment sync and updates when the agent moves to another resource group. The worker has the patch permission on Nodes |
| Replica Pods on Kubernetes | The cluster gateway adds session and kernel after the Pod is registered; before that they are `undefined` |
| Store access | The chart puts a NetworkPolicy on the stores so only the Collector, Manager and vmauth reach them. vmauth checks sends from outside the cluster with the data source's auth secret |

Rejected: leave existing metrics without labels and join with other metrics at query time. The original metric has no label, so the server cannot add the matcher.

### Collection

![Metric collection paths](BEP-1097/collect.svg)

On Kubernetes, one OpenTelemetry Collector per node reads kubelet `/metrics/cadvisor`, exporters and inference engine metric endpoints, adds the Pod and Node labels and sends to that node's data source (remote write); for cAdvisor values it first moves the `pod` and `namespace` labels to resource attributes with `groupbyattrs`, and `k8sattributes` finds the Pod by those two values. On bare-metal and remote sites a Prometheus agent reads the node agent and inference engines, and Manager provides the target list, labels and destination data source through service discovery. No metrics sidecar runs per session.

| Metric | Bare-metal | Kubernetes |
|---|---|---|
| Session CPU, memory, network, disk I/O | node agent | The Collector renames the values it reads to `backendai_container_utilization{container_metric_name, value_type}`. `container_metric_name` is cpu_util, mem, net_rx, net_tx, io_read or io_write, and `value_type` is current, capacity or pct. `pct` is current / capacity x 100, with capacity 1000 for cpu_util (millicores of one core) and the memory limit for mem. `current` is in millicores (rate per second) for cpu_util, bytes for mem, bytes per second for net_rx and net_tx and cumulative bytes for io_read and io_write. net and io have no `capacity` or `pct` |
| Session GPU | node agent | Run dcgm-exporter 4.8.3 or later with `--kubernetes` and `--kubernetes-enable-dra`, with its service account token mounted and get, list and watch on `resourceslices`; an existing one needs the same, otherwise session GPU metrics are empty. The metric names and units of 4.9.0 or later are read too. The Collector sends two series to the store instead of the original. The session metric is `cuda_util` (capacity: GPU count x 100) and `cuda_mem` (capacity: GPU memory) of `backendai_container_utilization`. The node metric keeps only the GPU number, UUID, model, agent id and resource group id labels and deletes the rest, `dra_claim_name` and Pod labels included. A GPU shared by several sessions has one node series, and the session metric is the value of the whole GPU, not the share of the session |
| Inference engine (vLLM, SGLang) | The deployment's metric endpoint (port, path) | Same |
| Node | node agent device metrics, node-exporter | node-exporter, dcgm-exporter |
| Metrics from logs | Not applicable | The Collector's count connector sends line counts per condition and attribute as metrics |
| Default items | CPU, memory, network and disk I/O per kernel; utilization and memory per GPU | Same; others are added by configuration. Disk I/O counts block device I/O only, so I/O served by tmpfs, network filesystems or the page cache is left out, and it is empty without block I/O |

| Component | Install | When absent |
|---|---|---|
| Collector, dcgm-exporter | Included in the chart and can be turned off. An existing dcgm-exporter, such as the GPU Operator's, can be used. The Collector needs `nodes/metrics` and watch on pods and nodes, and the dcgm-exporter the chart installs needs get, list and watch on pods and `resourceslices` | Those metrics are empty |
| node-exporter | Optional; an existing one can be used | Node OS metrics are empty |
| Per-node data source | Manager generates the Collector configuration with an exporter per node name | Sent to the default data source |
| Inference engine metric presets | Included by default as a category per engine (requests, KV cache usage, time to first token, tokens per second) | Users query with PromQL |
| Recording rules | Scope sums for long-range graphs and heavy percentiles, keeping the scope labels. Sums without per-session labels do not show in session metric queries of agent, resource group and global scopes | Computed from the original series |
| Dropped series | Series of Pods Backend.AI did not create, and labels such as container id and image | Not applicable |
| Local k8s stack | An optional variable of `scripts/k8s-local-stack.sh` runs VictoriaMetrics, the Collector and node-exporter in kind and registers the store as the default metric data source | Metric results are empty |

Rejected: a sidecar per session. One process per node can read all containers, while a sidecar uses resources per session and needs extra device permission to read GPUs.

### Data sources and stores

![Features that use metrics](BEP-1097/consumers.svg)

Metric and log stores are registered as data sources in the Manager DB, and the plugin named by the store kind (`kind`) handles queries and configuration checks. A data source can be selected per node, and one metric query runs on one data source. The metric plugin is the Prometheus query API, and the default stores are VictoriaMetrics and VictoriaLogs (Apache 2.0).

| Item | Rule |
|---|---|
| Data source | Name, signal (`metric`, `log`), `kind`, `config` (query address, send address, secret references), one default per signal. Managed by superadmin; authenticated users read the names |
| Node mapping | One data source per node and signal. Metric queries of session, deployment and agent scopes run on the data source of their nodes, 400 if there are several. Log queries and line counts merge per data source results (BEP-1103). Other scopes use the input data source, or the default |
| Plugin | Configuration checks, queries, health checks, Collector exporter configuration. Implemented against the external system's public protocol without importing its server module or code |
| Server setting | `-metric-store-url` of Manager and worker creates the default data source when none exists, and is not read afterwards |
| Local install | VictoriaMetrics and VictoriaLogs single node |
| Staging, production | Always HA. VictoriaMetrics cluster (replication factor 2, 3 vmstorage), two vmauth. The Collector sends to two VictoriaLogs; queries use one and switch to the other on failure |
| Migration | Preset `${{labels}}` becomes empty, `${{window}}` becomes `time_window` (the server default if empty), `${{group_by}}` becomes `group_labels`. Auto scaling rules and utilization idle checkers move to source `session_metric` with the preset's PromQL. Preset permission rows, entity labels and the GraphQL Node are deleted |

| Feature | Query | When there is no store or result |
|---|---|---|
| Metric query, utilization views | Instant or range | 503 without a store, 502 on store failure, an empty list without results |
| Auto scaling | The rule's source (`session_metric`, `agent_metric`, `session_log`, `agent_log`) and condition, queried at one instant by the deployment and the agents of its replicas. A metric gives one PromQL value, a log gives the line count in the window (conditions as in the BEP-1103 query conditions). Threshold, step, cooldown and replica range are the current rule fields. Records the last value, evaluation time and status (`ok`, `no_data`, `multiple_values`, `query_failed`) | No decision; the replica count is kept |
| Idle checker | The same sources and conditions, queried by the session and the agents of its kernels. For logs, zero lines in the window means idle | No decision; the session is not terminated |
| Rule permission | The creator's query permission on the source is checked on create, update and every evaluation (node logs: superadmin, monitor). Without it at evaluation the status is `query_failed`. The last value is returned only to users with query permission on the source | Not applicable |

Rejected: keep the store address only in server settings. Every address change redeploys Manager api and the worker, and nodes cannot use different stores.

Rejected: AGPL stores (Loki, Mimir) as the default. Shipping them can conflict with customer license policies, and Apache 2.0 stores with the same features exist.

Rejected: merge results from the data sources of the nodes in a scope. `sum`, `topk` and `histogram_quantile` would be computed per store and give wrong values.

## Impact

- API: the metric preset run API is replaced by the PromQL query API, and metric presets remain as a list only.
- Auto scaling, idle checker: hold a source and condition instead of `metric_preset_id`.
- Permission: the metric permission types and the metric preset RBAC entity are removed (BEP-1102).
- Collection: `nodes/metrics`, pods and nodes watch, Node patch, and a metric endpoint on deployment revisions.
- Operators: register a data source to query metrics, and update dashboards that use the old labels.
- Operators: install HA stores on staging and production, and set cost limits on the stores.
- WebUI: metric views use the PromQL query API, user charts and data source names.

## Implementation Order

1. Data source: store registration, per-node selection and the Prometheus query plugin resolve the data source goal
2. PromQL query: scope label injection and rejection rules resolve the PromQL metric query goal
3. Metric presets and user charts: the preset list switch, migration and chart storage resolve the user chart goal
4. Auto scaling and idle checker: per-source rules, observed state and migration resolve that goal
5. Bare-metal collection: node agent labels and service discovery resolve the common label goal
6. Kubernetes collection: Node label, Collector, engine metrics, chart, local stack resolve session and engine goals

## References

- [BEP-1050](BEP-1050-prometheus-query-preset-system.md): this BEP replaces preset execution
- [BEP-1056](BEP-1056-scope-linked-metric-catalog.md): superseded by this BEP
- [BEP-1084](BEP-1084-v2-architecture.md): components and the transport of metrics
- [BEP-1086 aggregate](BEP-1086/aggregate.md): permission of aggregates by scope
- [BEP-1089](BEP-1089-v2-agent-contract.md): registration and reports of the node agent
- [BEP-1091](BEP-1091-v2-accelerator-plugins.md): accelerator plugins
- [BEP-1099](BEP-1099-v2-kubernetes-runtime.md): kernel Pod labels
- [BEP-1102](BEP-1102-v2-permission-model.md): judging dangling fields
- [BEP-1103](BEP-1103-v2-logs.md): log collection and reads by scope
