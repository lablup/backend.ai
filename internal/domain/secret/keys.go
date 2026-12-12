package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"fmt"
)

// KeySize is the size of a data encryption key and of a key encryption key.
const KeySize = 32

// nonceSize is the size of a newly drawn nonce. A stored value carries its own nonce.
const nonceSize = 12

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidKeyMaterial, err)
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, nonceSize)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidKeyMaterial, err)
	}
	return gcm, nil
}

// sealed is what one encryption produced: the nonce it drew and the ciphertext with its tag.
type sealed struct {
	nonce      []byte
	ciphertext []byte
}

func seal(key, plaintext []byte, aad string) (sealed, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return sealed{}, err
	}
	nonce := make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return sealed{}, fmt.Errorf("draw a nonce: %w", err)
	}
	return sealed{nonce: nonce, ciphertext: gcm.Seal(nil, nonce, plaintext, []byte(aad))}, nil
}

func unseal(key, nonce, ciphertext []byte, aad string) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, fmt.Errorf("%w: the nonce is %d bytes, not %d", ErrDecryptionFailed, len(nonce), gcm.NonceSize())
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, []byte(aad))
	if err != nil {
		return nil, fmt.Errorf("%w: the authentication tag did not verify", ErrDecryptionFailed)
	}
	return plaintext, nil
}

// keyEncryptionKey is a versioned key that wraps data encryption keys.
type keyEncryptionKey struct {
	id       KeyID
	material []byte
}

func newKeyEncryptionKey(id KeyID, material []byte) (keyEncryptionKey, error) {
	if id == "" {
		return keyEncryptionKey{}, fmt.Errorf("%w: a key encryption key needs an id", ErrInvalidKeyMaterial)
	}
	if len(material) != KeySize {
		return keyEncryptionKey{}, fmt.Errorf("%w: the key %q must be %d bytes but is %d", ErrInvalidKeyMaterial, id, KeySize, len(material))
	}
	return keyEncryptionKey{id: id, material: material}, nil
}

// wrap encrypts the data encryption key. The blob is the nonce followed by the ciphertext.
func (k keyEncryptionKey) wrap(dek []byte, aad string) (WrappedKey, error) {
	s, err := seal(k.material, dek, aad)
	if err != nil {
		return WrappedKey{}, err
	}
	return WrappedKey{KeyID: k.id, Blob: append(s.nonce, s.ciphertext...)}, nil
}

// String and GoString hide the key material.
func (k keyEncryptionKey) String() string   { return "keyEncryptionKey(" + string(k.id) + ")" }
func (k keyEncryptionKey) GoString() string { return k.String() }

func (k keyEncryptionKey) unwrap(w WrappedKey, aad string) ([]byte, error) {
	if len(w.Blob) <= nonceSize {
		return nil, fmt.Errorf("%w: the wrapped key is %d bytes, too short to unwrap", ErrDecryptionFailed, len(w.Blob))
	}
	dek, err := unseal(k.material, w.Blob[:nonceSize], w.Blob[nonceSize:], aad)
	if err != nil {
		return nil, fmt.Errorf("the key wrapped by %q: %w", k.id, err)
	}
	return dek, nil
}

func newDataKey() ([]byte, error) {
	dek := make([]byte, KeySize)
	if _, err := rand.Read(dek); err != nil {
		return nil, fmt.Errorf("draw a data key: %w", err)
	}
	return dek, nil
}
