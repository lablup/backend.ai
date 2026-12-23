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

	"github.com/google/uuid"
)

// Errors of the verification, wrapped with the reason. ErrInvalid covers a body that is not
// a request.
var (
	ErrBadSignature   = errors.New("storage proxy: signature does not match")
	ErrExpired        = errors.New("storage proxy: request expired")
	ErrNameMismatch   = errors.New("storage proxy: file name does not match the content")
	ErrTTLTooLong     = errors.New("storage proxy: request expiry is later than the longest ttl")
	ErrTargetMismatch = errors.New("storage proxy: state is not of the expected Storage Proxy and volume")
)

const (
	minKeyLen = 32
	// The contexts start the signed bytes, so a request signature is not a state signature.
	macContext      = "bai-storage-proxy-request-v1\n"
	stateMacContext = "bai-storage-proxy-state-v1\n"
	usageMacContext = "bai-storage-proxy-usage-v1\n"

	defaultMaxFileSize   = 64 << 10
	minMaxFileSize       = 1 << 10
	maxMaxFileSize       = 4 << 20
	defaultMaxRequestTTL = time.Hour
	minMaxRequestTTL     = time.Minute
	maxMaxRequestTTL     = 24 * time.Hour
)

// Key is a worker key: the symmetric key that the Manager worker signs requests with and the
// Storage Proxy worker verifies with, and the other way round for the state files. It has a
// version, which the signed body carries so a verifier holding several keys picks one.
type Key struct {
	version int
	b       []byte
}

// NewKey copies b into a Key of the version. The version is 1 or more and b has at least 32 bytes.
func NewKey(version int, b []byte) (Key, error) {
	if version < 1 || version > maxKeyVersion {
		return Key{}, fmt.Errorf("%w: key version %d is not 1 to %d", ErrInvalid, version, maxKeyVersion)
	}
	if len(b) < minKeyLen {
		return Key{}, fmt.Errorf("%w: worker key has %d bytes, at least %d", ErrInvalid, len(b), minKeyLen)
	}
	return Key{version: version, b: bytes.Clone(b)}, nil
}

// Version is the version of the key.
func (k Key) Version() int { return k.version }

// Options tune the parse and the verification of the files. Build a Parser or a Verifier from
// them; both check them with Complete.
type Options struct {
	// MaxFileSize is the size in bytes of the largest request, state or heartbeat file. Zero
	// means 64 KiB; it is 1 KiB to 4 MiB. The caller reads a file through
	// io.LimitReader(r, MaxFileSize+1), so a longer file is not read whole and fails the size check.
	MaxFileSize int
	// MaxRequestTTL is the longest time a request lives: Verify rejects an expiry later than
	// now plus it. Zero means 1h; it is 1m to 24h.
	MaxRequestTTL time.Duration
}

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.MaxFileSize == 0 {
		o.MaxFileSize = defaultMaxFileSize
	}
	if o.MaxRequestTTL == 0 {
		o.MaxRequestTTL = defaultMaxRequestTTL
	}
	if o.MaxFileSize < minMaxFileSize || o.MaxFileSize > maxMaxFileSize {
		return Options{}, fmt.Errorf("%w: max file size %d is not %d to %d", ErrInvalid, o.MaxFileSize, minMaxFileSize, maxMaxFileSize)
	}
	if o.MaxRequestTTL < minMaxRequestTTL || o.MaxRequestTTL > maxMaxRequestTTL {
		return Options{}, fmt.Errorf("%w: max request ttl %s is not %s to %s", ErrInvalid, o.MaxRequestTTL, minMaxRequestTTL, maxMaxRequestTTL)
	}
	return o, nil
}

// sum is the HMAC-SHA256 of the context and the canonical body, in lower case hex.
func (k Key) sum(context string, body []byte) string {
	m := hmac.New(sha256.New, k.b)
	m.Write([]byte(context))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

func (k Key) check() error {
	if len(k.b) < minKeyLen {
		return fmt.Errorf("%w: worker key is not set", ErrInvalid)
	}
	return nil
}

func (k Key) macRequest(r Request) (string, error) {
	if err := k.check(); err != nil {
		return "", err
	}
	body, err := r.Canonical()
	if err != nil {
		return "", err
	}
	return k.sum(macContext, body), nil
}

func (k Key) macState(s OperationState) (string, error) {
	if err := k.check(); err != nil {
		return "", err
	}
	body, err := s.Canonical()
	if err != nil {
		return "", err
	}
	return k.sum(stateMacContext, body), nil
}

// Sign sets the key version of the request, validates it and returns it with the HMAC of its
// canonical form.
func Sign(key Key, r Request) (SignedRequest, error) {
	r.KeyVersion = key.version
	sum, err := key.macRequest(r)
	if err != nil {
		return SignedRequest{}, err
	}
	return SignedRequest{Request: r, HMAC: sum}, nil
}

// Encode returns the content of the request file.
func (s SignedRequest) Encode() ([]byte, error) {
	return json.Marshal(s)
}

// Verifier checks the request files and the state files with the worker keys. It holds every
// key version that is still accepted.
type Verifier struct {
	*Parser
	keys map[int]Key
}

// NewVerifier returns a Verifier for the keys, one per version. opts is checked with
// Options.Complete.
func NewVerifier(keys []Key, opts Options) (*Verifier, error) {
	p, err := NewParser(opts)
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: no worker key", ErrInvalid)
	}
	byVersion := make(map[int]Key, len(keys))
	for _, k := range keys {
		if err := k.check(); err != nil {
			return nil, err
		}
		if _, dup := byVersion[k.version]; dup {
			return nil, fmt.Errorf("%w: worker key version %d twice", ErrInvalid, k.version)
		}
		byVersion[k.version] = k
	}
	return &Verifier{Parser: p, keys: byVersion}, nil
}

func (v *Verifier) key(version int) (Key, error) {
	k, ok := v.keys[version]
	if !ok {
		return Key{}, fmt.Errorf("%w: key version %d", ErrBadSignature, version)
	}
	return k, nil
}

// Verify parses the content of the request file in strict JSON, validates the request, finds
// the key of its version, compares the HMAC in constant time, checks that the file name is
// the one of the signed operation id and attempt, and then checks the expiry against now: it
// is not past and not later than now plus MaxRequestTTL. It returns the request that is safe
// to run.
func (v *Verifier) Verify(data []byte, name FileID, now time.Time) (Request, error) {
	s, err := v.ParseRequest(data)
	if err != nil {
		return Request{}, err
	}
	key, err := v.key(s.KeyVersion)
	if err != nil {
		return Request{}, err
	}
	want, err := key.macRequest(s.Request)
	if err != nil {
		return Request{}, err
	}
	if !hmac.Equal([]byte(s.HMAC), []byte(want)) {
		return Request{}, ErrBadSignature
	}
	if name.OperationID != s.OperationID || name.Attempt != s.Attempt {
		return Request{}, fmt.Errorf("%w: file %s holds %s", ErrNameMismatch, FileName(name.OperationID, name.Attempt), FileName(s.OperationID, s.Attempt))
	}
	if now.Unix() >= s.ExpiresAt {
		return Request{}, fmt.Errorf("%w: expired at %d", ErrExpired, s.ExpiresAt)
	}
	if s.ExpiresAt > now.Add(v.opts.MaxRequestTTL).Unix() {
		return Request{}, fmt.Errorf("%w: expires at %d, later than %s from now", ErrTTLTooLong, s.ExpiresAt, v.opts.MaxRequestTTL)
	}
	return s.Request, nil
}

// ExpectedState is what the Manager worker requested: the file id of the request, and the
// Storage Proxy and the volume it was for. VerifyState rejects a state of anything else.
type ExpectedState struct {
	FileID
	StorageProxyID uuid.UUID
	Volume         string
}

// VerifyState parses the content of a state file in strict JSON, validates the state, finds
// the key of its version, compares the HMAC in constant time and checks that the operation id,
// the attempt, the storage proxy id and the volume are the expected ones, which the Manager
// requested. A state with a wrong HMAC is an error, so the caller never reads `succeeded` from
// a file the Storage Proxy worker did not write. The state has no expiry.
func (v *Verifier) VerifyState(data []byte, want ExpectedState) (OperationState, error) {
	name := want.FileID
	s, err := v.ParseState(data)
	if err != nil {
		return OperationState{}, err
	}
	key, err := v.key(s.KeyVersion)
	if err != nil {
		return OperationState{}, err
	}
	sum, err := key.macState(s.OperationState)
	if err != nil {
		return OperationState{}, err
	}
	if !hmac.Equal([]byte(s.HMAC), []byte(sum)) {
		return OperationState{}, ErrBadSignature
	}
	if name.OperationID != s.OperationID || name.Attempt != s.Attempt {
		return OperationState{}, fmt.Errorf("%w: file %s holds %s", ErrNameMismatch, FileName(name.OperationID, name.Attempt), FileName(s.OperationID, s.Attempt))
	}
	if s.StorageProxyID != want.StorageProxyID || s.Volume != want.Volume {
		return OperationState{}, fmt.Errorf("%w: state of %s on %q, expected %s on %q", ErrTargetMismatch, s.StorageProxyID, s.Volume, want.StorageProxyID, want.Volume)
	}
	return s.OperationState, nil
}
