---
name: store-entity-share
type: constraints
description: "Row locks of an offer of a deployment or an ingress and the target name of a share"
scope: internal/store/api/entityshare
keywords: [entityshare, offer, IngressTargetName]
sources:
  - internal/store/api/entityshare/queries.sql
  - internal/store/api/entityshare/write.go
  - internal/store/api/entityshare/names.go
  - internal/domain/entityshare/entityshare.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# entity share store

The locks of an offer of a share. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## An offer of an ingress locks its row

- An offer of an entity share of an ingress locks the ingress row `FOR SHARE`. The request to purge it (an `UPDATE`) and its deletion wait for that lock, and the deletion removes the share with it. The offer locks no target, group or frontend besides the ingress row, so it does not deadlock with the deletion order. An offer of an ingress whose deletion is wanted is a conflict. A read of a share returns, as the target name, the name of the session or the deployment joined with the app name or the port (`entityshare.IngressTargetName`), and runs one more query per page for the ingress targets.

## An offer locks the row of its target

- An offer of a `deployment` or an `ingress` locks its row `FOR SHARE`. A purge of it waits for the offer to commit and removes the share with its node. An offer of an ingress that is already purged is not found.
