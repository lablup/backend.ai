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
| Devices a kernel got | Does not exist yet (`internal/runtime/kubernetes/kernels.go`) | A user with the READ of the agent lists the sessions that used one device | (no issue yet) |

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

| Reported value | Name in the NVIDIA driver | Rule |
|---|---|---|
| UUID | `uuid` | Identifies the device. Without one, the position does |
| Position | driver, pool, device name | After a replacement another device gets the same name. Only a complete newest generation of a pool is read |
| Model name | `productName` | Without one, recorded without a model |
| Generation | `architecture` | Empty when missing |
| Memory | capacity `memory` | A device without it, or outside the condition of `GPUDeviceAttributes`, is not recorded, as today |
| Shareable | `allowMultipleAllocations` | Not shareable when missing |
| Other attributes | Every attribute the driver publishes | Stored as published |

The settings `GPUModelAttribute`, `GPUGenerationAttribute` and `GPUUUIDAttribute` of the execution environment change the attribute names; an empty one uses the NVIDIA name.

Rejected: installing a device collector on the nodes. The DRA driver already publishes the same values.

Rejected: using the Node labels of GPU Feature Discovery. A label holds one model per node and does not tell devices apart.

### Stored data

![The data of the device information](BEP-1105/data.svg)

A device model is a new entity in the resource group of entities (`resource`). A device of a node is a field of the agent, and a device a kernel got is a field of the session. A model name and memory reported together for the first time make one device model, and an administrator renames a model or merges models that are the same device.

| Data | Values | Rule |
|---|---|---|
| Device model (`device_models`) | Vendor, display name, generation, memory | A purge is 409 while a request, a kernel or a device of a node refers to it |
| Model name (`device_model_names`) | driver, model name in the driver, memory, device model | One per driver, name and memory. A MIG device has the name of its GPU and another memory, so it is another model |
| Device of a node (`agent_devices`) | agent, device model, UUID, position, memory, shareable, raw attributes, time missing | One per agent and UUID, or per agent and position without a UUID |
| Device a kernel got (`kernel_devices`) | kernel, device of the node, memory received | Kept after the kernel ends and deleted with the session |
| Request (`kernel_groups`) | The chosen device model | Empty means any model |
| Placement (`kernels`) | The decided device model and the memory of one device | Decided at placement for a kernel that asks for a GPU. Only the model empty means devices without a model; the memory empty too means an older kernel not filled yet |

| Item | Rule |
|---|---|
| Update | Only the devices that differ from the last report are written |
| Replaced device | When another UUID is reported at a position, the old device stays as a missing one and the new one is recorded |
| Missing device | The time is recorded and the device leaves the placement. A running kernel is not ended. The time is cleared when the same UUID returns. The row is deleted 7 days after it went missing when no record of a kernel refers to it |
| Merge | Only between models of the same memory. 409 while a kernel waits for its allocation. The model names and the references of requests, placements and devices move together to the model that stays, so the next report of a node does not create a merged model again |
| Allocation | The worker watches the allocation of the ResourceClaim and records it with the state of the kernel. A kernel that ended before is shown as unknown. The memory received of a device that is not shared is that of the device |
| Total and free count | Not stored but computed. Only the devices that are not missing, of agents that can take sessions, count. The free count leaves out reserved devices too |
| Existing columns | `device_count`, `device_memory` and `device_shareable` of `agent_resources` are dropped after the placement and the placement calculation API read the new data |

Rejected: storing only the model and count per node. It is enough for the placement but cannot find the sessions that used a faulty device.

Rejected: one slot per device model (`cuda.h100`). Limits and usage would be split by model, and each new model would need a slot.

### Request and placement

![Requesting and placing by device model](BEP-1105/placement.svg)

A kernel group can choose one `deviceModelId` with `cudaDevices` or `cuda.mem`. The placement decides the agent and the device model and records them on the kernel; a request that chose none gets one of the models of that node or its devices without a model. Kubernetes allocates only devices of the decided one, so the free count of the placement and the real allocation count the same devices.

| Item | Rule |
|---|---|
| Candidate node | For whole devices, a node with enough free devices of the chosen model. For a memory share, a node where the model has a shareable device and the request is within the memory of one device and the free memory of the shareable devices |
| Free count | Computed per model and memory: all devices, less those placed whole, less the sum of the shares ÷ the device memory, rounded up. A kernel with a recorded allocation counts only devices that are not missing |
| Request without a model | In the order of today, the first node where the devices of one model, or the devices without a model of one memory, meet the request. Of those there that meet it: the smaller memory, then a named model, then more free devices |
| Devices without a model | Counted as one group per memory. They are candidates only for a request without a model, also on a node that has only such devices, and the claim asks for a device without a model name |
| `cuda.mem` | The settlement is the decided memory × number of devices (BEP-1091). The capacity of a node is the sum of all device memory and changes in the same step as the placement |
| ResourceClaim | Whole devices and memory shares both ask only for devices of the decided memory and model name. With several names in the model, any of them matches |
| No node can meet it | A model with no recorded device in the resource group is rejected with 400 at the create, and at the activation of a deployment revision. Otherwise the session waits, and the placement calculation API answers the shortage |

Rejected: writing the model name in the request as text. Names differ by driver, and a renamed model would break stored requests.

### Reads and permissions

![Who reads the device information](BEP-1105/permission.svg)

The device models and counts of a resource group are read with the READ of the resource group, and each device with the READ of the agent. In a default installation the role presets `domain_admin`, `project_admin`, `project_member` and `user_owner` have the READ of the agent, so the users of a project read each device too. The devices a kernel got are read with the session READ, and the answer holds the UUID, the position and the attributes only with the READ of the agent.

| Read or change | Decided by |
|---|---|
| Read of a device model | READ of the new permission type `device_model`, which every signed-in user has through the public scope |
| Rename, merge and purge of a device model | UPDATE and HARD_DELETE of `device_model`, held only by a superadmin |
| Total and free count per device model of a resource group | READ of the resource group |
| Devices of a node | READ of the agent |
| Model and memory of the devices a kernel got | READ of the session |
| UUID, position and attributes of the devices a kernel got | READ of the session and of the agent. The position holds the node name |
| Sessions that used one device | READ of the agent. Only the sessions with READ are listed |

## Impact

- BEP-1091: this BEP replaces its stored device information and its rule of counting only the smallest devices.
- BEP-1099: the execution environment gets three settings, and the state of a kernel gets its allocation.
- BEP-1102: it gets the permission type `device_model`.
- API: kernel group, kernel, resource group, agent and placement calculation get fields. Existing requests still work.
- Existing sessions: running kernels are filled from their allocation first. Until then the agent gets no GPU kernel.
- Operators: they tidy the names and duplicates of the device models made automatically.
- Architecture guide: the resource and workload figures get the device model and the two device fields.

## Implementation Order

1. Device record: the node report and the automatic device models resolve the device record and device model goals
2. Device model management: rename and merge tidy duplicate models
3. Devices a kernel got: recording the allocation and filling the running kernels resolve that goal
4. Placement: request, candidates, capacity, claim and calculation API resolve placement by device model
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
