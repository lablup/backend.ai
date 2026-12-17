// Package workerstorageproxy is the store of the worker keys of the Storage Proxies (BEP-1100):
// the symmetric keys the Manager worker signs the operation requests with and verifies the states
// with. A key is stored in the encrypted form of domain/secret (`bai-enc:`) under a key
// encryption key that only the config of the worker has, and the DB role of the API server has no
// privilege on the table.
//
//   - WorkerKeys reads the keys of a Storage Proxy, decrypts them and returns one
//     storageproxy.Key per version. A value in the plaintext form, a key of the wrong size and a
//     value that does not decrypt are errors, and no key of the set is returned then.
//   - InsertWorkerKey encrypts a key under the write provider of the pool and stores it. It is for
//     the registration of a Storage Proxy and for the tests; the worker reads only.
package workerstorageproxy
