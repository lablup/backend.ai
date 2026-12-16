// Package fake is an in-memory runtime of kernels and networks for tests and for a worker
// started without a real runtime. Requests are idempotent by name. A test changes what the
// runtime reports with the methods of Kernels and Networks.
package fake
