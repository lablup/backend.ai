// Package workerexecutionenvironment is the store of the execution environments the worker reads
// to build their runtimes. List returns every environment with the resource group of an
// environment without a node label key (`resource_groups.execution_environment_id`) and the material of its credential: the kind, the settings, the decrypted secret and the
// `updated_at` of the credential, which the registry compares to see a rotation, and the GPU and Pod
// settings. A row whose device attributes are not an object of strings
// is listed with `Unavailable` set. A credential
// that is not ready is left out. The secret stays in the worker; the API never reads it.
// RecordCapabilities writes what an environment can do, which the api store reads.
package workerexecutionenvironment
