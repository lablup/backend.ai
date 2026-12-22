// Package modeldefinitionservice reads the model definition file of a model vfolder: the YAML or
// TOML text a user writes, as the manager of `main` reads it.
//
// Parse takes the name of the file and its content. The name picks the format: `.toml` is TOML,
// `.yaml` and `.yml` are YAML, and any other name is an error. It returns the JSON form that
// deployment.ServingOf reads, normalized by deployment.NormalizeDefinitionFile. ok is false for a
// file that holds nothing (empty, or a YAML null), which counts as no file. A file that does not
// parse, or whose top level is not a mapping, is an error.
//
// It reads no file: the caller gets the content from the Storage Proxy.
package modeldefinitionservice
