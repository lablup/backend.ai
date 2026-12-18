// Package workerregistrycredential is the store that gives the worker the login of a container
// registry, for the runtimes that pull an image with it (`runtime/kubernetes`).
//
//   - Login returns the access values of a registry as a `containerregistry.Login` (host,
//     user name, password): those of its ready credential of the kind `basic` (the user name and
//     the password) or, when it has none, of the kind `token` (the user name of the credential,
//     `token` when it has none, and the token). The host is the host of the URL of the
//     registry, and the whole URL for a URL with no host.
//     A credential with an empty password or token is an error. A registry with no such
//     credential (a local registry, or one that uses an AWS key) needs none: the answer is false.
//   - The store builds no runtime format; the runtime builds it from the values.
//   - The secret is decrypted here and stays in the worker; it is read at the call and kept
//     nowhere.
package workerregistrycredential
