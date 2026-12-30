// Package kernelentrypoint is the contract of the kernel entrypoint (cmd/kernel-entrypoint,
// BEP-1090): the environment variables, the arguments, the result JSON and the exit codes. The
// Manager worker writes them and the entrypoint reads them.
//
// Arguments: `kernel-entrypoint [-- <command of the image>...]` starts the kernel.
// `kernel-entrypoint app list`, `app start <name>` and `app stop <name>` ask the running one about
// its apps: a start reads a StartAppRequest, or nothing, from the standard input, and each prints a
// Result and exits with ExitOK, ExitFailure or ExitUsage.
package kernelentrypoint
