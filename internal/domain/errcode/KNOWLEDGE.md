---
name: errcode
type: reference
description: "Unavailable and BadGateway, the Reason of an error and the operation of a shared check"
scope: internal/domain/errcode
keywords: [errcode, Unavailable, BadGateway, Reason, During]
sources:
  - internal/domain/errcode
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# errcode

The codes of `domain/errcode` a store answers with. Background across packages is in the [store layout](../../store/KNOWLEDGE.md).

## An error says which kind of failure it is

- `errcode.Unavailable` (503) is a feature the installation has not set up (a metric query with no metric data source), or an outside service a request cannot be served without for now (the read of the model definition file from the Storage Proxy in the creation of a model deployment, BEP-1104); `errcode.BadGateway` (502) is another outside service that did not answer or failed.
- `errcode.Reason` is the message of an error without its code, for an answer that lists the errors of several choices (the configurations a recipe start leaves out).
- `errcode.During` gives an error the operation of the request, for a check that several operations share.
