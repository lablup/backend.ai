// Package workerregistrycredential is the store that gives the worker the login of a container
// registry, for the runtimes that pull an image with a Secret (`runtime/kubernetes`).
//
//   - DockerConfigJSON returns the `.dockerconfigjson` of a registry: the login of its ready
//     credential of the kind `basic` (the user name and the password) or, when it has none, of the
//     kind `token` (the user name of the credential, `token` when it has none, and the token). The
//     key of the entry is the host of the URL of the registry. A registry with no such credential
//     (a local registry, or one that uses an AWS key) needs none: the answer is false.
//   - The secret is decrypted here and stays in the worker; it is read at the call and kept
//     nowhere.
package workerregistrycredential
