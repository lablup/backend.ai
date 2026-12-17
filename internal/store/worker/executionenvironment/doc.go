// Package workerexecutionenvironment is the store of the execution environments the worker reads
// to build their runtimes. List returns every environment with the name of its resource group
// and the material of its credential: the kind, the settings and the decrypted secret. The
// secret stays in the worker; the API never reads it.
package workerexecutionenvironment
