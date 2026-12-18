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

The first release supports NVIDIA whole GPUs, device memory shares (DRA consumable capacity, no isolation) and static MIG. For static MIG, the operator creates the instances in advance and declares each MIG instance as a separate slot.

| Candidate | Status |
|---|---|
| MIG | Static configuration is in the first release. `cuda_open` in main uses MIG only for UUID resolution. Dynamic MIG is later |
| MPS | In the NVIDIA DRA driver document |
| time-slicing | In the NVIDIA DRA driver document |
| DRA sharing | In the first release as the device memory share. Isolation of memory and SMs is later |

Rejected alternative: bring `cuda.shares` of main as a slot; it is accepted only as an input name of a request and converted to `cuda.mem`.

## References

- Rebellions toolkit, Furiosa, Tenstorrent, NVIDIA DRA and Gaudi documents
