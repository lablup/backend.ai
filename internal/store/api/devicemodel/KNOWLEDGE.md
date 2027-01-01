---
name: store-device-model
type: constraints
description: "Deletion of referenced device models, vendor and memory"
scope: internal/store/api/devicemodel
keywords: [device_models, kernel_devices]
sources:
  - internal/store/api/devicemodel/write.go
  - internal/store/api/devicemodel/rows.go
  - internal/store/api/devicemodel/queries.sql
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# device model store

The references to a device model. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A referenced device model stays

- A device model that a device, a kernel, a kernel group, a revision (the requested model) or a waiting component of a deployment group (in its stored values) refers to is not deleted; its `device_model_names` rows go with it. `kernel_devices` rows go with their kernel or replica and keep their device from deletion, so an agent with such a record cannot be deleted.
- A NULL `device_models.vendor` is an unknown vendor. A kernel with a device model has a device memory; a kernel with a memory only got a device with no model name. The memory of a name, a device and a kernel is that of the model it refers to.
- A merge is rejected while a kernel, or a replica without a session, waits for its device: the replica has no device model of its own, so the model of its revision decides, and moving the revision would change what a running Pod was created for.
