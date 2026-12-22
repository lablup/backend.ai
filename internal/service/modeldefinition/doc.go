// Package modeldefinitionservice reads the model definition file of a model vfolder: the YAML or
// TOML text a user writes, as the manager of `main` reads it.
//
// Parse takes the name of the file and its content. The name picks the format: `.toml` is TOML,
// `.yaml` and `.yml` are YAML, and any other name is an error. It returns the JSON form that
// deployment.ServingOf reads, normalized by deployment.NormalizeDefinitionFile. ok is false for a
// file that holds nothing (empty, or a YAML null), which counts as no file. A file that does not
// parse, or whose top level is not a mapping, is an error. So is a YAML file that is over 4 MiB
// with its aliases written out, or holds an alias of itself, and any file nested over 100 levels
// (the parts of a TOML key count) or with a mapping of over 1,000 keys. A key that is not a string is read as
// one, and `.nan` and `.inf` as null.
//
// It reads no file: the caller gets the content from the Storage Proxy.
package modeldefinitionservice
