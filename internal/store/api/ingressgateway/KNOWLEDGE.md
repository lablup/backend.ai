---
name: store-ingress-gateway
type: constraints
description: "Lock order of an ingress gateway create and update"
scope: internal/store/api/ingressgateway
keywords: [ingressgateway, lock order, execution environment]
sources:
  - internal/store/api/ingressgateway/ops.go
  - internal/store/api/ingressgateway/specs.go
  - internal/store/api/ingressgateway/queries.sql
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# ingress gateway store

The locks of an ingress gateway write. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A create locks the execution environment first

- A create of an ingress gateway locks the row of the execution environment `FOR SHARE` and checks the Gateway namespace, so an update or a purge of the environment waits for the create to end. The create takes this lock before the lock of the ingress gateway group: a frontend create holds its resource group while it waits for the group, and a write of the cluster of a resource group or of the namespace holds the environment while it waits for the resource group, so the other order deadlocks the three. An update of an ingress gateway locks the group first, shared, which a claim does not wait for. `ingress_gateways.settings` is `entityext.Settings` through an override in `sqlc.yaml`.
