---
name: store-ingress-address
type: reference
description: "Reads of ingress frontend addresses and the public purpose of openToPublic"
scope: internal/store/common/ingressaddress
keywords: [ingressaddress, openToPublic, PublicAddressOf]
sources:
  - internal/store/common/ingressaddress
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# store ingressaddress

The reads of the addresses of ingress frontends. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## The addresses of ingress frontends are read in one place

| Package | Does | api | worker |
|---|---|---|---|
| `ingressaddress` | Reads the ingress frontends of deployments, several with one statement, for the rule of the public address (`ingressfrontend.PublicAddressOf`), and what one frontend of a deployment or a session is written to its cluster from. It imports no `domain/<entity>`: the caller gives the rows to the rule | Read | Read |

- The `openToPublic` a deployment is read with and filtered by counts the public purpose of the current group of a frontend and, while the frontend has a URL, of its previous group (`store/common/ingressaddress` reads both).
