// Package devicecount reads the devices of agents and the GPU their kernels hold (BEP-1105). The
// stores of the API server and of the worker call it with the transaction of their operation and
// count the result with internal/domain/gpufit, whose Device and Hold have the same fields. It
// imports internal/store/common/db and internal/domain.
package devicecount
