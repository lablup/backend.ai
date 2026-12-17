package storageproxy

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// State is the state of an operation attempt.
type State string

// The states of a state file. The file is created as running when the Storage Proxy worker
// claims the request.
const (
	StateRunning   State = "running"
	StateSucceeded State = "succeeded"
	StateFailed    State = "failed"
)

// States lists every state.
func States() []State {
	return []State{StateRunning, StateSucceeded, StateFailed}
}

// OperationState is the content of a state file `state/<operation id>.<attempt>`, without the
// HMAC. KeyVersion is the version of the worker key that signed it (SignState sets it).
// RelativePath is the path of the vfolder a succeeded create or clone made, relative to the
// volume root. ErrorCode and Message are set on a failed attempt.
type OperationState struct {
	OperationID    string    `json:"operation_id"`
	Attempt        int       `json:"attempt"`
	KeyVersion     int       `json:"key_version"`
	StorageProxyID uuid.UUID `json:"storage_proxy_id"`
	Volume         string    `json:"volume"`
	State          State     `json:"state"`
	RelativePath   string    `json:"relative_path"`
	ErrorCode      string    `json:"error_code"`
	Message        string    `json:"message"`
}

// Validate checks the state and the fields it carries.
func (s OperationState) Validate() error {
	if _, err := ParseOperationID(s.OperationID); err != nil {
		return err
	}
	if s.Attempt < 1 || s.Attempt > maxAttempt {
		return fmt.Errorf("%w: attempt %d is not 1 to %d", ErrInvalid, s.Attempt, maxAttempt)
	}
	if s.KeyVersion < 1 || s.KeyVersion > maxKeyVersion {
		return fmt.Errorf("%w: key version %d is not 1 to %d", ErrInvalid, s.KeyVersion, maxKeyVersion)
	}
	if s.StorageProxyID == uuid.Nil {
		return fmt.Errorf("%w: storage proxy id is empty", ErrInvalid)
	}
	if err := validateVolume(s.Volume); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if s.RelativePath != "" {
		if err := ValidateRelativePath(s.RelativePath); err != nil {
			return err
		}
	}
	if s.ErrorCode != "" {
		if err := validateName(s.ErrorCode, maxErrorCodeLen, "_.:-"); err != nil {
			return fmt.Errorf("%w: error code: %w", ErrInvalid, err)
		}
	}
	if len(s.Message) > maxMessageLen || !validText(s.Message) {
		return fmt.Errorf("%w: message is not valid text of at most %d bytes", ErrInvalid, maxMessageLen)
	}
	switch s.State {
	case StateRunning:
		if s.RelativePath != "" || s.ErrorCode != "" || s.Message != "" {
			return fmt.Errorf("%w: a running state carries no result", ErrInvalid)
		}
	case StateSucceeded:
		if s.ErrorCode != "" || s.Message != "" {
			return fmt.Errorf("%w: a succeeded state carries no error", ErrInvalid)
		}
	case StateFailed:
		if s.ErrorCode == "" || s.RelativePath != "" {
			return fmt.Errorf("%w: a failed state has an error code and no path", ErrInvalid)
		}
	default:
		return fmt.Errorf("%w: state %q", ErrInvalid, s.State)
	}
	return nil
}

// Canonical returns the normalized body that the HMAC of the state covers: the JSON of every
// field in the order of OperationState, with no space and no HTML escape.
func (s OperationState) Canonical() ([]byte, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return canonicalJSON(s)
}

// SignedState is the content of a state file: the state and the HMAC of its canonical form,
// in lower case hex, made with the worker key under its own context, so a request signature
// is not a state signature.
type SignedState struct {
	OperationState
	HMAC string `json:"hmac"`
}

// SignState sets the key version of the state, validates it and returns it with its HMAC. The
// Storage Proxy worker signs every state file it writes.
func SignState(key Key, s OperationState) (SignedState, error) {
	s.KeyVersion = key.version
	sum, err := key.macState(s)
	if err != nil {
		return SignedState{}, err
	}
	return SignedState{OperationState: s, HMAC: sum}, nil
}

// Encode returns the content of the state file.
func (s SignedState) Encode() ([]byte, error) {
	return json.Marshal(s)
}

// Heartbeat is the content of the heartbeat file the Storage Proxy worker updates, and the
// `updated_at` of the api response: an RFC 3339 time.
type Heartbeat struct {
	UpdatedAt time.Time `json:"updated_at"`
}
