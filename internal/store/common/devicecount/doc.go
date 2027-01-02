// Package devicecount reads the devices of agents and the GPU their kernels (BEP-1105) and their
// replicas without a session (BEP-1110, store/common/replicaallocation) hold. The stores of the
// API server and of the worker call it with the transaction of their operation and count the
// result with internal/domain/gpufit, whose Device and Hold have the same fields. It imports
// internal/store/common/db and internal/domain.
package devicecount
