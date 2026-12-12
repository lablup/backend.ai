// Package secret is the stored form of a secret (BEP-1065) and the envelope encryption that
// writes it. It is wire compatible with the Python implementation of `main`
// (`ai.backend.manager.secret`).
//
// The stored form of version 1 is
//
//	bai-enc:1:<provider>:<key id>:<wrapped key>:<nonce>:<ciphertext>
//
// The last three fields are base64url. A value without the `bai-enc:` marker is legacy
// plaintext. A key encryption key (KEK) wraps the data encryption key (DEK) of one value, and
// the DEK encrypts the value (AES-256-GCM). The context (`<table>.<column>` of the secret) is the
// associated data of both, so a value read under another context fails to decrypt.
//
// Value parses and serializes the stored form, KeyProvider encrypts and decrypts through
// one source of KEKs (ConfigProvider reads them from the config), and Pool routes a read to
// the provider the value names and a write to the write provider. The rotation CLI and the bulk
// re-encryption are not here.
package secret
