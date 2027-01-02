---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-22
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Session and Node Logs

## Goals

Users query the logs of the sessions and nodes they can see by scope, and read them from the log store after the session ends.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Session log query | Does not exist yet (`api/graphql/session.graphqls`) | The logs of a finished session are queried by session id | BAI-2535 |
| Log query by scope | Does not exist yet (`api/graphql/`) | A project scope query returns only the logs of sessions with session READ | (no issue yet) |
| Node log query | Does not exist yet (`api/graphql/`) | superadmin and monitor query a node's logs by agent scope | (no issue yet) |
| Log data source | Does not exist yet (`internal/manager/app/app.go` has only the metric store address) | VictoriaLogs is registered as a log data source and queried | (no issue yet) |
| Kubernetes log collection | Does not exist yet (`TerminateKernel` in `internal/runtime/kubernetes/kernels.go`) | The last output of a kernel that ended by itself stays in the store | (no issue yet) |

## Non-goals

- A log query API for server components (manager, worker, api): seen in operations tools.
- Log collection on bare-metal nodes: a later BEP.
- How Kubernetes nodes map to agents: a follow-up BEP. The current mapping goes to the Node label.
- Background task logs of main (`/_/logs`)
- Log-based alerts and views
- Retention values of the log store: the store's operations documents.
- Plugins for other stores such as Loki: added when a customer install has that store.

## Design

### Log fields and reads by scope

![Reading logs by scope](BEP-1103/scope-read.svg)

Session logs (`session_log`) and node logs (`agent_log`) are dangling fields of session and agent and have no permission type (BEP-1102). The server checks READ on the parent entity in the scope and always passes the scope's label conditions to the store query. Query conditions use a server-defined format, not the store's query language, and the data source plugin converts them to its own query.

| Scope | Session logs | Node logs |
|---|---|---|
| session, deployment | READ on that session or deployment | Not queried |
| user, project, domain | Scope label with session READ on the whole scope, the session id list with READ on only some | Not queried |
| agent, resource group | superadmin, monitor | superadmin, monitor. They contain Pod names and images of other projects |
| global | superadmin, monitor | superadmin, monitor |

| Item | Rule |
|---|---|
| API | GraphQL `scopedSessionLogConnection(scope: SessionLogScope)`, `scopedAgentLogConnection(scope: AgentLogScope)`, global with the `admin` prefix. REST `POST /v2/session-logs/scoped/search/cursor`, and the same shape for agents |
| Conditions | Time range, kernel, stream (stdout, stderr), contained text. A session query defaults to the main kernel from the session's creation to its end |
| Result | Lines of time, session, kernel, stream and body, in time order |
| Cursor | The read position per store (time and the sequence within the same time). Continues only with the same conditions, and running sessions are read on with the cursor (no follow). Returns only lines older than the current time minus the ingest delay (server setting). When the query instance changes, the cursor is rejected (409) and the client queries again |
| Scope conditions | The plugin passes them apart from the user's conditions (`extra_stream_filters` for VictoriaLogs). Contained text is escaped as a substring filter: it matches anywhere in the body, case-sensitive |
| Line count query | The number of lines in a range with the same conditions. The plugin converts it to the store's aggregate (`stats count()` for VictoriaLogs). Cost limits as for metric queries. Used by auto scaling and the idle checker |
| Shared sessions | Queried by session id. user and project queries include only the original owner's |

Rejected: open the store's query language (LogsQL, LogQL) to users. Each store has its own language, and the server cannot guarantee that the scope conditions reach into subqueries and joins. Aggregates over logs are queried as metrics made from logs (BEP-1097).

Rejected: a log-only permission type (`session_log` READ). There is no need to block only the logs from a user who can see the session, and dangling fields are judged in one way.

### Log data source

![Log data sources and the query path](BEP-1103/stores.svg)

The log store is a BEP-1097 data source (signal `log`), a data source is selected per node, and a query reads every registered log data source and merges the results in time order, as the data source of a node at the time a session ran is not stored. The first plugin is `victorialogs`, and other stores add a plugin with the same query contract. An install without a data source receives only the logs of running kernels through the kernel log request of BEP-1099.

| Item | Rule |
|---|---|
| First plugin | `victorialogs`. The Collector sends over OTLP, and queries are converted to LogsQL |
| Remote sites, remote clusters | The site's Collector sends to the data source of its node |
| Without a data source | Only the session scope is queried. The api records a request row and waits a set time until the worker with the lease receives the logs through `pods/log` (BEP-1099). Other scopes return 503. The response has the same shape as with a data source: stream and cursor have no value, and time is filled from `timestamps` of `pods/log`. The time range and contained text conditions apply to the stored output, and a stream condition is 400 (invalid input) |
| Store errors | No store and store failure are told apart with the same errors as metric queries (503, 502) |
| Earlier logs | A session query whose kernels have a migrated `kernels.container_log` returns the stored output and does not query the store. Its lines have no time and no stream, the time range is not applied and a stream condition is 400 (invalid input) |

Rejected: assign a store per resource group. The Collector of a node is the unit that sends logs, and when a node moves to another resource group its logs split between two stores.

Rejected: query running sessions through the Kubernetes API even with a store. One session's logs split into two paths and lines go missing or repeat at the boundary.

### Kubernetes collection

![Log collection on a node](BEP-1103/collect.svg)

The node's OpenTelemetry Collector that gathers metrics (BEP-1097) runs a separate log pipeline and sends to the log store. Labels are the same `backendai_<kind>_id` as metrics; the Collector sets them from Pod labels, and the agent id from the BEP-1097 Node label `backend.ai/agent-id`, and stores them as stream fields. The Job and Pod of a kernel that ended by itself are deleted after a grace period, a kernel with a terminate request is deleted at once, and the Collector sends the lines read up to then.

| Item | Rule |
|---|---|
| Targets | Session logs are stdout and stderr of kernel Pods. Node logs are kubelet and the container runtime. Other Pods are excluded |
| Stream fields | All `backendai_*` ids, one stream per kernel |
| Body | The app decides only the body. The body is not parsed into `backendai_*` fields |
| Read position | The Collector stores it on the node and continues after a restart |
| Volume limits | The Collector's memory limit and the store's ingest limit. Overflowing lines are deleted and counted in Collector metrics |
| Deletion grace | 60 seconds by default for the Job and Pod deletion of `release_kernels`, 0 without a store |
| Separation from metrics | Separate pipelines and send queues, so a burst of logs does not delay metric sends |

Rejected: a log sidecar per session. One process per node can read the log files of all containers, while a sidecar uses resources per session.

Rejected: a separate log-only collector (Fluent Bit and others). One more DaemonSet per node, and the label rules are managed in two places.

## Impact

- Permission: the Collector reads `/var/log/pods` and the journal of the node.
- API: log query APIs are added and replace `GET /session/{name}/logs` of main.
- WebUI: the session log view uses the new query API and cursor.
- Auto scaling, idle checker: can decide on the line count of a log condition (BEP-1097).
- Operators: register a log data source so logs of finished sessions remain, and install HA on staging and production.
- Resources: the Pod of a self-ended kernel stays for the grace period. Allocations return when the kernel terminates.

## Implementation Order

1. Log data source: the `victorialogs` plugin and the request without a store resolve the log data source goal
2. Reads by scope: field declaration, permission checks, label conditions and the API resolve the log query goals
3. Kubernetes collection: the Collector log pipeline, deletion grace and chart resolve the Kubernetes log collection goal

## References

- [BEP-1097](BEP-1097-v2-metrics.md): metric labels, Collector, data sources
- [BEP-1099](BEP-1099-v2-kubernetes-runtime.md): kernel Pod deletion, kernel log request
- [BEP-1102](BEP-1102-v2-permission-model.md): judging dangling fields
