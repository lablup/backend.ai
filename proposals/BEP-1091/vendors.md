<!-- context-for-ai
type: detail-doc
parent: BEP-1091 (v2 Accelerator Plugins)
scope: support status of first-release and later vendors, fractional GPU candidates
depends-on: [kubernetes.md]
-->

# BEP-1091: Vendor scope

## Design

### Support status per vendor

![First-release and later vendors](acc-vendors.svg)

The first release covers the five vendors that have a Python implementation in main.

| Vendor | CDI device attachment |
|---|---|
| NVIDIA | Python `cuda_open` has a CDI path |
| AMD | Python `rocm` attaches with `Devices` |
| Rebellions | `rbln-ctk cdi generate` and the engine version (Docker 25 or later, containerd 1.7 or later). Python `rebel100` uses CDI, the `atom` family uses `Devices` |
| Furiosa RNGD | Python `rngd` uses `Devices` and `IPC_LOCK` |
| Gaudi | Python `habana` attaches with `Devices` |

| Later vendor | Status |
|---|---|
| Tenstorrent | DRA driver document (Kubernetes 1.33 or later) |
| Furiosa Warboy | Python `warboy` implementation |
| HyperAccel | Python `hyperaccel` implementation |
| TPU | Python discovers the TPU VM with gcloud |
| Graphcore IPU | Python `ipu` implementation |

### Fractional GPU

![Fractional GPU approach](acc-fractional.svg)

The first release supports only NVIDIA whole GPUs and static MIG. For static MIG, the operator creates the instances in advance and declares each MIG instance as a separate slot.

| Candidate | Status |
|---|---|
| MIG | Static configuration is in the first release. `cuda_open` in main uses MIG only for UUID resolution. Dynamic MIG is later |
| MPS | In the NVIDIA DRA driver document |
| time-slicing | In the NVIDIA DRA driver document |
| DRA sharing | Consumable capacity is described in the NVIDIA DRA driver document |

Rejected alternative: bring `cuda.shares` of main into the first release, because the public `cuda_open` of main has no fractional slot and only the mock plugin does, so the required scope cannot be confirmed.

## References

- Rebellions toolkit, Furiosa, Tenstorrent, NVIDIA DRA and Gaudi documents
