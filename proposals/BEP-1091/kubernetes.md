<!-- context-for-ai
type: detail-doc
parent: BEP-1091 (v2 Accelerator Plugins)
scope: DRA by default on Kubernetes, device plugin fallback, mapping between slots and device classes
depends-on: []
-->

# BEP-1091: Kubernetes device path

## Design

### DRA by default and device plugin fallback

![Kubernetes device path](acc-k8s.svg)

Kubernetes uses DRA by default, and uses a device plugin when the vendor DRA driver does not exist or is alpha. kube-scheduler picks the devices, and the worker only computes the remaining resources per node from `ResourceSlice` or `status.allocatable`, using a list that passes through the cluster gateway.

| Vendor | Kubernetes device path |
|---|---|
| NVIDIA | DRA driver `gpu.nvidia.com`: whole GPU, MIG, MPS, time-slicing |
| AMD | DRA driver (beta, updated 2026-01) |
| Furiosa RNGD | DRA driver `npu.furiosa.ai` (alpha, RNGD only, Kubernetes 1.34 or later) |
| Gaudi | Device plugin (DaemonSet) |

Rejected alternative: make the device plugin the default, because DRA can express device attributes and sharing.

### Mapping between slots and device classes

![Mapping between slots and device classes](acc-slotmap.svg)

The mapping table is configuration and is not put in code. The same slot maps to a device class in DRA and to a resource name in a device plugin.

| Slot | Mapping |
|---|---|
| `cuda.mem` | DRA driver `gpu.nvidia.com`. A memory share requests a device memory capacity, whole devices use `ExactCount` |
| `rngd.device` | DRA driver `npu.furiosa.ai`, device plugin while it is alpha |
| Other slots | Set in the configuration |

## References

- Kubernetes DRA, and the NVIDIA, ROCm and Furiosa DRA driver documents
- Gaudi Kubernetes Device Plugin document
