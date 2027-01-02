---
name: store-api
type: design-rationale
description: "Why only the API server store decides permissions and records, row specs in writers, ungated catalogs and relation filters"
scope: internal/store/api
keywords: [store/api, Writer, row.Create, SignedInGet, ReadSignedIn, Link.Where, Gate]
sources:
  - internal/store/api/standard/signedin.go
  - internal/store/api/search/relation.go
  - internal/store/common/row/write.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: draft
---

# store/api

Background that spans the `store/api` packages. The rules are in [AGENTS.md](AGENTS.md) and the layout between packages is in the [store layout](../KNOWLEDGE.md).

## The API server store owns permissions and records

- Only `store/api/<entity>` calls the permission, the audit, the permission graph and the desired state history. The worker has no requester and no permission decision.
- The action name of an operation is `rbac.Operation.ActionName` ([domain/rbac](../../domain/rbac/AGENTS.md)).

## A write of an entity is a row spec inside the body of a Writer

- For a create, update or purge request the body of a `Writer` runs a [`common/row`](../common/row/AGENTS.md) spec, which writes the graph rows and the history.
- `store/api/domain` is built this way.
- A catalog with no graph node (metric presets and their categories) creates without `row.Create`, with the `INSERT` of its own queries.

## A catalog open to everyone is read with no gate

- The permission graph has nothing to decide for a row with no owner, scope or permission type, so every signed-in user reads it.
- A standard operation goes through `standard.SignedInGet`, `SignedInBulkGet` or `SignedInSearch` (`PublicSearchable`).
- They call `pipeline.ReadSignedIn` and `ReadSignedInBulk`, the reads by an actor with no permission decision.
- A list that is not a standard operation and the read of the global values (`globalsettings`) call `ReadSignedIn` themselves.
- The search of data source names reads a separate type that holds the public columns only.

## A relation filter counts only the related rows the user may read

- It concerns a filter that reads rows the parent does not own (the sessions of a resource group).
- It applies to a scoped search, and to a search decided by the READ of one parent that reads with `searcher.Global` (`SearchUsable`).
- When the filter uses the relation, the body collects the ids of the related rows, decides the readable ones with `Gate.Unrestricted` and `Gate.Bulk`, and puts them in `Link.Where`.
- [search](search/AGENTS.md) defines how a filter is built.
