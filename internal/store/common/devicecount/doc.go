// Package devicecount reads the devices of agents and the GPU their kernels hold as the groups of
// internal/domain/gpufit. The API server and the worker both call it with the transaction of
// their operation. It imports internal/store/common/db and internal/domain.
package devicecount
