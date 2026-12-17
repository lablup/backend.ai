// Package workerregistrycredential is the store that gives the worker the login of a container
// registry, for the runtimes that pull an image with a Secret (`runtime/kubernetes`).
//
//   - DockerConfigJSON returns the `.dockerconfigjson` of a registry: the login of its ready
//     credential of the kind `basic` (the user name and the password) or, when it has none, of the
//     kind `token` (the user name of the credential, `token` when it has none, and the token). The
//     key of the entry is the host of the URL of the registry, and `https://index.docker.io/v1/` for
//     Docker Hub (`registry-1.docker.io`, `index.docker.io`, `docker.io`), the key the kubelet matches for an image of `docker.io`.
//     A credential with an empty password or token is an error. A registry with no such credential
//     (a local registry, or one that uses an AWS key) needs none: the answer is false.
//   - The secret is decrypted here and stays in the worker; it is read at the call and kept
//     nowhere.
package workerregistrycredential
