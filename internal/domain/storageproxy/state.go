package storageproxy

import (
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

// Encode returns the content of the state file.
func (s OperationState) Encode() ([]byte, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(s)
}

// ParseState parses the content of a state file in strict JSON and validates it.
func (o Options) ParseState(data []byte) (OperationState, error) {
	var s OperationState
	if err := decodeStrict(o, data, &s); err != nil {
		return OperationState{}, err
	}
	if err := s.Validate(); err != nil {
		return OperationState{}, err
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
