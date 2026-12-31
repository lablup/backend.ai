---
name: store-ingress-gateway-group
type: constraints
description: "Relation links of domains and projects to a gateway group, its locks and default"
scope: internal/store/api/ingressgatewaygroup
keywords: [ingressgatewaygroup, is_default, Gateway]
sources:
  - internal/store/api/ingressgatewaygroup/relations.go
  - internal/store/api/ingressgatewaygroup/specs.go
  - internal/store/api/ingressgatewaygroup/queries.sql
  - internal/store/api/ingressgateway/specs.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# ingress gateway group store

The relations and the default of ingress gateway groups. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A relation of a gateway group locks the group

- A domain or a project that may use an ingress gateway group has a row in `entity_ingress_gateway_group_relations` and governs the group under READ (the scope binding of a relation). A link and an unlink lock the group row `FOR NO KEY UPDATE`, which orders them with the frontend creates and moves that hold the group `FOR SHARE`. An unlink keeps the frontends that exist and rejects new creates and moves. The default group of a purpose is the row with `is_default`, not a fixed name. The Gateway namespace and name of a `kubernetes` ingress gateway are columns of `ingress_gateways`, and one Gateway of an execution environment serves one ingress gateway.
