---
name: store-network
type: constraints
description: "Owner session and allowed scope of a network, network isolation of an environment"
scope: internal/store/api/network
keywords: [networks, allowed_scope, network_isolation]
sources:
  - internal/store/api/network/specs.go
  - internal/store/api/network/store.go
  - internal/store/api/network/queries.sql
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# network store

The columns of a network. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A network has an owner session and a scope

- `networks.owner_session_id` has the type `entity.SessionID` by the `sqlc.yaml` override. It is nullable, so it is a pointer.
- `networks.allowed_scope` is `isolated` or `project` (check constraint, default `isolated`). `execution_environments.network_isolation` is `NOT NULL DEFAULT true`, and `gateway_namespace` is nullable and never empty.
- On Kubernetes, `project` lets the kernel Pods and the replica Pods of the project connect to the Pods of the network. A replica Pod is in no network, so the scope of a network lets no Pod connect to it (`internal/runtime/kubernetes`).
