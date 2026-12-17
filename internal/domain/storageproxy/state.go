package storageproxy

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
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

// OperationState is the content of a state file `state/<operation id>.<attempt>`.
// RelativePath is the path of the vfolder a succeeded create or clone made, relative to the
// volume root. ErrorCode and Message are set on a failed attempt.
type OperationState struct {
	OperationID  string `json:"operation_id"`
	Attempt      int    `json:"attempt"`
	State        State  `json:"state"`
	RelativePath string `json:"relative_path"`
	ErrorCode    string `json:"error_code"`
	Message      string `json:"message"`
}

// Validate checks the state and the fields it carries.
func (s OperationState) Validate() error {
	if err := validateName(s.OperationID, maxOperationIDLen, "_:-"); err != nil {
		return fmt.Errorf("%w: operation id: %w", ErrInvalid, err)
	}
	if s.Attempt < 1 || s.Attempt > maxAttempt {
		return fmt.Errorf("%w: attempt %d is not 1 to %d", ErrInvalid, s.Attempt, maxAttempt)
	}
	if s.RelativePath != "" {
		if err := ValidateRelativePath(s.RelativePath); err != nil {
			return err
		}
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
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// SignedState is the content of a state file: the state and the HMAC of its canonical form,
// in hex, made with the worker key under its own context, so a request signature is not a
// state signature.
type SignedState struct {
	OperationState
	HMAC string `json:"hmac"`
}

// SignState validates the state and returns it with its HMAC. The Storage Proxy worker signs
// every state file it writes.
func SignState(key Key, s OperationState) (SignedState, error) {
	sum, err := key.macState(s)
	if err != nil {
		return SignedState{}, err
	}
	return SignedState{OperationState: s, HMAC: hex.EncodeToString(sum)}, nil
}

// Encode returns the content of the state file.
func (s SignedState) Encode() ([]byte, error) {
	return json.Marshal(s)
}

// ParseState parses the content of a state file in strict JSON and validates the state. It
// does not check the HMAC: the Storage Proxy api, which has no key, passes the state through
// unchanged, and Verifier.VerifyState checks it.
func (o Options) ParseState(data []byte) (SignedState, error) {
	var s SignedState
	if err := decodeStrict(o, data, &s); err != nil {
		return SignedState{}, err
	}
	if err := s.Validate(); err != nil {
		return SignedState{}, err
	}
	return s, nil
}

// Heartbeat is the content of the heartbeat file the Storage Proxy worker updates. UpdatedAt
// is in Unix seconds.
type Heartbeat struct {
	UpdatedAt int64 `json:"updated_at"`
}

// Time is the time of the last update.
func (h Heartbeat) Time() time.Time {
	return time.Unix(h.UpdatedAt, 0).UTC()
}

// ParseHeartbeat parses the content of the heartbeat file in strict JSON.
func (o Options) ParseHeartbeat(data []byte) (Heartbeat, error) {
	var h Heartbeat
	if err := decodeStrict(o, data, &h); err != nil {
		return Heartbeat{}, err
	}
	if h.UpdatedAt <= 0 {
		return Heartbeat{}, fmt.Errorf("%w: updated at %d is not positive", ErrInvalid, h.UpdatedAt)
	}
	return h, nil
}
