// Package modeldefinitionservice reads the model definition file of a model vfolder, the YAML or
// TOML text a user writes, as the manager of `main` reads it, and writes the revisions of model
// deployments with it.
//
// Parse takes the name of the file and its content. The name picks the format: `.toml` is TOML,
// `.yaml` and `.yml` are YAML, and any other name is an error. It returns the JSON form that
// deployment.ServingOf reads, normalized by deployment.NormalizeDefinitionFile. ok is false for a
// file that holds nothing (empty, or a YAML null), which counts as no file. A file that does not
// parse, or whose top level is not a mapping, is an error. So is a YAML file that is over 4 MiB
// with its aliases written out, or holds an alias of itself, any file nested over 100 levels
// (the parts of a TOML key count) or with a mapping of over 1,000 keys, and a TOML file with over
// 10,000 keys and table headers in all. A key that is not a string is read as one, and `.nan` and
// `.inf` as null.
//
// Reader.Read reads the file of one model folder through Files, which the Storage Proxy client of
// the app implements. Writer creates a model deployment, a deployment with a model included, and
// adds model revisions, and revisions of an owned deployment: it decides the permission through its Store, reads the file with no
// transaction open and then writes through the Store. A failure of the first read is carried as the error of the file, so
// the write judges the permission and a write that needs the file answers that error. GroupWriter
// does the same for the model deployment components of a deployment group: it reads each folder and
// path once, all within GroupOptions.ReadTimeout, and stops reading after one the Storage Proxy
// cannot serve.
package modeldefinitionservice
