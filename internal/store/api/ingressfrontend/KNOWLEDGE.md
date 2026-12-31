---
name: store-ingress-frontend
type: reference
description: "Reads of ingresses and the create of the ingress of a session app"
scope: internal/store/api/ingressfrontend
keywords: [ingressfrontend, createSessionIngress]
sources:
  - internal/store/api/ingressfrontend/ingress.go
  - internal/store/api/ingressfrontend/read.go
  - internal/store/api/ingressfrontend/create_session_ingress.go
  - internal/store/api/ingressfrontend/queries.sql
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# ingress frontend store

The reads of ingresses and the create for an app of a session. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## Ingresses and their frontends are read and made by one store

- The single read and the bulk get of ingresses are read by the store of the frontends (`store/api/ingressfrontend`), deciding the READ of the ingress. They use the read shape of a frontend and run three statements whatever the number of ids.
- `createSessionIngress`, which makes the ingress of an app of an existing session, locks the session row `FOR NO KEY UPDATE`, checks its state and calls `ingressclaim.CreateAppIngress`. That lock makes one of two creates for an app succeed.
