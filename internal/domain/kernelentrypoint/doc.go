// Package kernelentrypoint is the contract of the kernel entrypoint (cmd/kernel-entrypoint,
// BEP-1090): the environment variables, the arguments, the result JSON and the exit codes. The
// Manager worker writes them and the entrypoint reads them.
//
// Arguments: `kernel-entrypoint [-- <command of the image>...]`.
package kernelentrypoint
