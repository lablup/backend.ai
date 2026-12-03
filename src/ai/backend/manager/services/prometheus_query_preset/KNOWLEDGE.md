---
name: prometheus-query-preset-service-shapes
type: decision-table
description: prometheus query preset service knowledge: why execute and preview run behind the global gate, which operations keep a service method, why the execute action name has no Global prefix
scope: src/ai/backend/manager/services/prometheus_query_preset
keywords: [PrometheusQueryPresetProcessors, ExecutePresetAction, PreviewPresetAction, PrometheusQueryPresetGlobalAction, global_execute_preset, global_preview_preset, global_scope, scoped_search_presets]
sources:
  - src/ai/backend/manager/services/prometheus_query_preset
  - src/ai/backend/manager/api/adapters/prometheus_query_preset
generated:
  by: claude-code/opus-5.5
  at: 2026-12-03
status: draft
---

# Prometheus query preset service: Knowledge

> Rules: `../AGENTS.md`. Adapter scenarios: [../../api/adapters/prometheus_query_preset/KNOWLEDGE.md](../../api/adapters/prometheus_query_preset/KNOWLEDGE.md).

Korean: [KNOWLEDGE.ko.md](KNOWLEDGE.ko.md)

A prometheus query preset stores a query template that the auto-scaling rules of a deployment and the monitoring tools run against Prometheus. This package keeps the stored catalog apart from the runs of its query, because the two need different permissions.

## The processor fields

`backend.ai mgr ops list --concern metric --entity prometheus_query_preset` prints the
wired list. Its output answers the entity type, shape, operation, gate and backing.

| Processor field | Authorized against | Failure mode |
|---|---|---|
| `global_create_preset`, `global_preview_preset`, `global_execute_preset` | the global gate | atomic |
| `get_preset`, `update_preset`, `purge_preset` | the preset | atomic |
| `scoped_search_presets` | the scope in the request | atomic |
| `partial_bulk_update_presets`, `partial_bulk_purge_presets` | each preset | partial bulk |

## Execute and preview run behind the global gate

- A preset query has no user label, so its result holds the series of every user.
- Every account reads a preset through public, so READ on the preset would let any user read every user's metrics.
- The global gate passes superadmin, and the monitor role on these reads; domain admins and users are rejected.
- Preview also requires superadmin at the API layer (`check_admin_only()`, `superadmin_required`), so execute is the only one the monitor role reaches.
- The audit row of a global action records the global entity type, not the preset id.

## Only the template checks and the Prometheus calls keep a service method

- Create, update and partial bulk update check the query template with the renderer before writing.
- Preview and execute call Prometheus.
- Get, scoped search, purge and partial bulk purge forward a repository spec, so they wire to the generic services.

## The execute action name keeps its old value

- `ExecutePresetAction` moved from the preset gate to the global gate without the `Global` prefix on the class or `action_name()`.
- `action_name()` stays `execute_prometheus_query_preset`, so the audit history of execute does not split.
- `PreviewPresetAction` set this precedent: the prefix is only on the processor field.
