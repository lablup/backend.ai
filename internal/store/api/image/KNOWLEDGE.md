---
name: store-image
type: constraints
description: "Row lock of an image update and the entrypoint and cmd a namespace scan writes"
scope: internal/store/api/image
keywords: [image, images.accelerators, entrypoint, cmd, namespace scan]
sources:
  - internal/store/api/image/specs.go
  - internal/store/api/image/queries.sql
  - internal/store/worker/containerregistrynamespacescan
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# image store

The writes of the images table. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## An image row is written by an update and by a scan

- An update takes the row lock before it reads the values it derives from (`images.accelerators` from the labels), and a request that a restricting foreign key would keep in `purging` (a purge request on an image a deployment revision preset refers to) is a conflict under the same lock.
- A namespace scan writes `images.entrypoint` and `images.cmd` from the image config on every upsert. NULL is a value not read (no scan yet, or one that cannot be kept); an image that has no command holds an empty array.
