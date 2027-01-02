---
name: store-device-count
type: reference
description: "Device counts of agents and the GPU their kernels hold"
scope: internal/store/common/devicecount
keywords: [devicecount, gpufit, GPU]
sources:
  - internal/store/common/devicecount
  - internal/domain/gpufit
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# store devicecount

The reading of the devices of agents. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## The devices and the GPU holds of agents are read in one place

| Package | Does | api | worker |
|---|---|---|---|
| `devicecount` | Reads the devices of agents and the GPU their kernels and their replicas without a session hold (BEP-1105, BEP-1110). A replica that got at least one whole device has every device it got counted as whole; of a replica with none the memory it got counts as shared. The entity store counts them with `domain/gpufit`: an agent with a GPU kernel that has no record of its group or devices, or a GPU replica that has no device record, has 0 free and takes no GPU | Schedule computation, device counts of a resource group | Placement |
