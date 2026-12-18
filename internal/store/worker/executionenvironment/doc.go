// Package workerexecutionenvironment is the store of the execution environments the worker reads
// to build their runtimes. List returns every environment with the id of its resource group
// and the material of its credential: the kind, the settings, the decrypted secret and the
// `updated_at` of the credential, which the registry compares to see a rotation, the name of the
// resource group and the GPU and Pod settings. A row whose device maps are not objects of strings
// is listed with `Unavailable` set. A credential
// that is not ready is left out. The secret stays in the worker; the API never reads it.
package workerexecutionenvironment
