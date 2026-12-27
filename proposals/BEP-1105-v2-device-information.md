---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-27
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Device Information

## Goals

Record each GPU of a node and group the GPUs by device model, so that a user can start a workload on a chosen model and the service can suggest settings that fit the device.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Device record | Does not exist yet. Only a count and a memory size per node (`migrations/0063_cuda_mem.sql`) | The model, UUID and memory of each GPU of a node can be read | (no issue yet) |
| Device model | Does not exist yet (`api/graphql/`) | Connecting a node with a new model makes its device model | (no issue yet) |
| Placement by device model | Does not exist yet (`internal/store/worker/session/queries.sql`) | A session that chose H100 gets an H100 and is not placed on an A100 node | (no issue yet) |
| Devices of a resource group | Does not exist yet (`api/graphql/resource-group.graphqls`) | A user reads the device models of a resource group and how many are free | (no issue yet) |
| Devices a kernel got | Does not exist yet (`internal/runtime/kubernetes/kernels.go`) | An administrator lists the sessions that used one device | (no issue yet) |

## Non-goals

- Storing and suggesting settings that fit a device: covered by the recipe BEP.
- Utilization, temperature and error counts of a device: read as node metrics (BEP-1097).
- The report format of the bare-metal node agent: the same device information is added to the contract of BEP-1089.
- Several GPU drivers in one cluster: covered by a later BEP.
- The slots of MIG and of devices other than CUDA: follow BEP-1091.
- A limit per device model: a limit stays an amount of `cuda.mem` (BEP-1098).

## Design

### Collecting the devices

![How the device information is collected](BEP-1105/collect.svg)

The DRA driver publishes the devices of a node and their attributes as a `ResourceSlice`, and the worker adds a device list to the node report from what it already watches. A device whose driver publishes no model name is recorded without a model, and a request that chose a model is not placed on it.

| Reported value | Name in the NVIDIA driver | When missing |
|---|---|---|
| Identity | driver, pool, device name | Always present |
| Model name | `productName` | Recorded without a model |
| Generation | `architecture` | Empty |
| Memory | capacity `memory` | The device is not recorded, as today |
| UUID | `uuid` | Empty |
| Shareable | `allowMultipleAllocations` | Not shareable |
| Other attributes | Every attribute the driver publishes | Stored as published |

The settings `GPUModelAttribute`, `GPUGenerationAttribute` and `GPUUUIDAttribute` of the execution environment change the attribute names; an empty one uses the NVIDIA name.

Rejected: installing a device collector on the nodes. The DRA driver already publishes the same values.

Rejected: using the Node labels of GPU Feature Discovery. A label holds one model per node and does not tell devices apart.

### Stored data

![The data of the device information](BEP-1105/data.svg)

A device model is a new entity in the resource group of entities (`resource`). A device of a node is a field of the agent, and a device a kernel got is a field of the session. A model name reported for the first time makes one device model, and an administrator renames a model or merges models that are the same device.

| Data | Values | Rule |
|---|---|---|
| Device model (`device_models`) | Vendor, display name, generation, memory | A purge is 409 while a device or a request uses it |
| Model name (`device_model_names`) | driver, model name in the driver, device model | One per driver and name. A merge moves it to the model that stays |
| Device of a node (`agent_devices`) | agent, device model, identity, UUID, memory, shareable, raw attributes, time seen, time missing | One per agent, driver, pool and name |
| Device a kernel got (`kernel_devices`) | kernel, device of the node, device model, UUID, memory received | Records the allocation. Kept after the kernel ends and deleted with the session. A purge of the agent only clears the reference to the device |
| Request (`kernel_groups`) | The chosen device model | Empty means any model |
| Placement (`kernels`) | The decided device model | Decided at placement for a kernel that asks for a GPU. Empty when placed on a device without a model |

| Item | Rule |
|---|---|
| Update | Only the devices that differ from the last report are written |
| Missing device | The time is recorded and the device leaves the placement. A running kernel is not ended. The time is cleared when the same name returns |
| Merge | Only between models of the same memory. The references of requests, placements and devices move together |
| Count and free count | Not stored. Computed from the devices and the placements |
| Existing columns | `device_count`, `device_memory` and `device_shareable` of `agent_resources` are dropped after the placement reads the new data |

Rejected: storing only the model and count per node. It is enough for the placement but cannot find the sessions that used a faulty device.

Rejected: one slot per device model (`cuda.h100`). Limits and usage would be split by model, and each new model would need a slot.

### Request and placement

![Requesting and placing by device model](BEP-1105/placement.svg)

A kernel group can choose one `deviceModelId` with `cudaDevices` or `cuda.mem`. The placement decides the agent and the device model together and records the model on the kernel, for a request that chose none too. Kubernetes allocates only devices of that model, so the free count of the placement and the real allocation count the same model.

| Item | Rule |
|---|---|
| Candidate node | It has devices of the chosen model that are not missing. Whole devices are decided by the free count, a memory share by the shareable devices and the memory of one device |
| Request without a model | The model of the smallest memory that meets the request. On a tie, the one with more free devices |
| Node with several models | Each model is counted on its own, not only the devices of the smallest memory as today. Devices without a model are counted together by memory and take only requests without a model |
| `cuda.mem` settlement | Memory of the decided model × number of devices (BEP-1091) |
| ResourceClaim | A model name condition joins the memory condition. With several names in the model, any of them matches |
| No node can meet it | The create is accepted and waits. The reason shows the missing model and count |
| Model not in the resource group | The create is rejected with 400. A deployment revision is rejected at activation |

Rejected: writing the model name in the request as text. Names differ by driver, and a renamed model would break stored requests.

### Reads and permissions

![Who reads the device information](BEP-1105/permission.svg)

A user reads only the device models and counts of a resource group, and an administrator with the READ of the agent reads each device. The devices a kernel got are read with the session READ, and the answer holds the UUID and the attributes only with the READ of the agent.

| Read or change | Decided by |
|---|---|
| List of device models | Any signed-in user |
| Rename, merge and purge of a device model | superadmin |
| Total and free count per device model of a resource group | READ of the resource group |
| Devices of a node | READ of the agent |
| Model and memory of the devices a kernel got | READ of the session |
| UUID and attributes of the devices a kernel got | READ of the session and of the agent |
| Sessions that used one device | READ of the agent. Only the sessions with READ are listed |

## Impact

- BEP-1091: this BEP replaces its stored device information and its rule of counting only the smallest devices.
- API: the kernel group input and the resource group, agent and kernel get new fields. Existing requests still work.
- Existing sessions: the device model of a running kernel is filled from its allocation; an ended kernel stays empty.
- Performance: there is one row per device. Only changed devices are written, so the writes per report do not grow.
- Operators: they tidy the names and duplicates of the device models made automatically.
- Architecture guide: the resource and workload figures get the device model and the two device fields.

## Implementation Order

1. Device record: the node report and the automatic device models resolve the device record and device model goals
2. Device model management: rename and merge tidy duplicate models
3. Devices a kernel got: recording the allocation resolves that goal
4. Placement: the request field, candidate nodes and ResourceClaim condition resolve placement by device model
5. Devices of a resource group: reading the count per model resolves that goal
6. Dropping the old columns: device information is read from one place

## References

- [BEP-1089](BEP-1089-v2-agent-contract.md): the report of the node agent
- [BEP-1091](BEP-1091-v2-accelerator-plugins.md): the GPU resource model and DRA requests
- [BEP-1097](BEP-1097-v2-metrics.md): node metrics
- [BEP-1098](BEP-1098-v2-resource-policies.md): resource limits
- [BEP-1099](BEP-1099-v2-kubernetes-runtime.md): execution environment settings and kernel requests
- [BEP-1102](BEP-1102-v2-permission-model.md): permissions of entities and fields
- ResourceSlice attributes in the NVIDIA DRA driver documentation
