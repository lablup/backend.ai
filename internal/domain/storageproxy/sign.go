package storageproxy

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Errors of the verification, wrapped with the reason. ErrInvalid covers a body that is not
// a request.
var (
	ErrBadSignature = errors.New("storage proxy: request signature does not match")
	ErrExpired      = errors.New("storage proxy: request expired")
)

const (
	minKeyLen = 32
	// macContext starts the signed bytes, so the same key signs nothing else the same way.
	macContext      = "bai-storage-proxy-request-v1\n"
	stateMacContext = "bai-storage-proxy-state-v1\n"

	defaultMaxFileSize = 64 << 10
	minMaxFileSize     = 1 << 10
	maxMaxFileSize     = 4 << 20
)

// Key is the worker key: the symmetric key that the Manager worker signs with and the
// Storage Proxy worker verifies with.
type Key struct {
	b []byte
}

// NewKey copies b into a Key. It has at least 32 bytes.
func NewKey(b []byte) (Key, error) {
	if len(b) < minKeyLen {
		return Key{}, fmt.Errorf("%w: worker key has %d bytes, at least %d", ErrInvalid, len(b), minKeyLen)
	}
	return Key{b: bytes.Clone(b)}, nil
}

// Options tune the parse of a file.
type Options struct {
	// MaxFileSize is the size in bytes of the largest request, state or heartbeat file. Zero
	// means 64 KiB; it is 1 KiB to 4 MiB.
	MaxFileSize int
}

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.MaxFileSize == 0 {
		o.MaxFileSize = defaultMaxFileSize
	}
	if o.MaxFileSize < minMaxFileSize || o.MaxFileSize > maxMaxFileSize {
		return Options{}, fmt.Errorf("%w: max file size %d is not %d to %d", ErrInvalid, o.MaxFileSize, minMaxFileSize, maxMaxFileSize)
	}
	return o, nil
}

// sum is the HMAC-SHA256 of the context and the canonical body.
func (k Key) sum(context string, body []byte) ([]byte, error) {
	if len(k.b) < minKeyLen {
		return nil, fmt.Errorf("%w: worker key is not set", ErrInvalid)
	}
	m := hmac.New(sha256.New, k.b)
	m.Write([]byte(context))
	m.Write(body)
	return m.Sum(nil), nil
}

func (k Key) mac(r Request) ([]byte, error) {
	body, err := r.Canonical()
	if err != nil {
		return nil, err
	}
	return k.sum(macContext, body)
}

func (k Key) macState(s OperationState) ([]byte, error) {
	body, err := s.Canonical()
	if err != nil {
		return nil, err
	}
	return k.sum(stateMacContext, body)
}

// Sign validates the request and returns it with the HMAC of its canonical form, in hex.
func Sign(key Key, r Request) (SignedRequest, error) {
	sum, err := key.mac(r)
	if err != nil {
		return SignedRequest{}, err
	}
	return SignedRequest{Request: r, HMAC: hex.EncodeToString(sum)}, nil
}

// Encode returns the content of the request file.
func (s SignedRequest) Encode() ([]byte, error) {
	return json.Marshal(s)
}

// decodeStrict decodes one JSON value of at most o.MaxFileSize bytes into v. An unknown
// field, a second value and trailing data are errors.
func decodeStrict[T any](o Options, data []byte, v *T) error {
	if len(data) == 0 || len(data) > o.MaxFileSize {
		return fmt.Errorf("%w: file size %d is not 1 to %d", ErrInvalid, len(data), o.MaxFileSize)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if len(bytes.TrimSpace(data[dec.InputOffset():])) > 0 {
		return fmt.Errorf("%w: data after the JSON value", ErrInvalid)
	}
	return nil
}

// ParseRequest parses the content of a request file in strict JSON and validates the request.
// It does not check the HMAC or the expiry: the Storage Proxy api, which has no key, uses it
// to take a body and write the request file with Encode.
func (o Options) ParseRequest(data []byte) (SignedRequest, error) {
	var s SignedRequest
	if err := decodeStrict(o, data, &s); err != nil {
		return SignedRequest{}, err
	}
	if err := s.Validate(); err != nil {
		return SignedRequest{}, err
	}
	return s, nil
}

// Verifier checks the request files with the worker key.
type Verifier struct {
	key  Key
	opts Options
}

// NewVerifier returns a Verifier. opts is checked with Options.Complete.
func NewVerifier(key Key, opts Options) (*Verifier, error) {
	if len(key.b) < minKeyLen {
		return nil, fmt.Errorf("%w: worker key is not set", ErrInvalid)
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Verifier{key: key, opts: opts}, nil
}

// Verify parses the content of a request file in strict JSON, validates the request,
// compares the HMAC in constant time and then checks the expiry against now. It returns
// the request that is safe to run.
func (v *Verifier) Verify(data []byte, now time.Time) (Request, error) {
	s, err := v.opts.ParseRequest(data)
	if err != nil {
		return Request{}, err
	}
	want, err := v.key.mac(s.Request)
	if err != nil {
		return Request{}, err
	}
	got, err := hex.DecodeString(s.HMAC)
	if err != nil || !hmac.Equal(got, want) {
		return Request{}, ErrBadSignature
	}
	if now.Unix() >= s.ExpiresAt {
		return Request{}, fmt.Errorf("%w: expired at %d", ErrExpired, s.ExpiresAt)
	}
	return s.Request, nil
}

// VerifyState parses the content of a state file in strict JSON, validates the state and
// compares the HMAC in constant time. A state with a wrong HMAC is an error, so the caller
// never reads `succeeded` from a file the Storage Proxy worker did not write. The state has no
// expiry.
func (v *Verifier) VerifyState(data []byte) (OperationState, error) {
	s, err := v.opts.ParseState(data)
	if err != nil {
		return OperationState{}, err
	}
	want, err := v.key.macState(s.OperationState)
	if err != nil {
		return OperationState{}, err
	}
	got, err := hex.DecodeString(s.HMAC)
	if err != nil || !hmac.Equal(got, want) {
		return OperationState{}, ErrBadSignature
	}
	return s.OperationState, nil
}
