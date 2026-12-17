package storageproxy

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

// Parser reads the files without a key: it checks the size and the form, and not the HMAC.
// The Storage Proxy api, which has no key, uses it to take a body and to pass a state through.
type Parser struct {
	opts Options
}

// NewParser returns a Parser. opts is checked with Options.Complete.
func NewParser(opts Options) (*Parser, error) {
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Parser{opts: opts}, nil
}

// MaxFileSize is the size of the largest file. Read a file through io.LimitReader(r, MaxFileSize()+1):
// the parse fails for a size over MaxFileSize, and a reader that is not limited reads the
// whole file first.
func (p *Parser) MaxFileSize() int { return p.opts.MaxFileSize }

// decodeStrict decodes one JSON value of at most limit bytes into v. An unknown field, a second
// value and trailing data are errors.
func decodeStrict[T any](limit int, data []byte, v *T) error {
	if len(data) == 0 || len(data) > limit {
		return fmt.Errorf("%w: file size %d is not 1 to %d", ErrInvalid, len(data), limit)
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

// validateHMAC checks 64 lower case hex characters.
func validateHMAC(s string) error {
	if len(s) != 2*sha256.Size {
		return fmt.Errorf("%w: hmac is not %d lower case hex characters", ErrInvalid, 2*sha256.Size)
	}
	for i := range len(s) {
		if c := s[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return fmt.Errorf("%w: hmac is not %d lower case hex characters", ErrInvalid, 2*sha256.Size)
		}
	}
	return nil
}

// ParseRequest parses the content of a request file in strict JSON and validates the request.
func (p *Parser) ParseRequest(data []byte) (SignedRequest, error) {
	var s SignedRequest
	if err := decodeStrict(p.opts.MaxFileSize, data, &s); err != nil {
		return SignedRequest{}, err
	}
	if err := s.Validate(); err != nil {
		return SignedRequest{}, err
	}
	if err := validateHMAC(s.HMAC); err != nil {
		return SignedRequest{}, err
	}
	return s, nil
}

// ParseState parses the content of a state file in strict JSON and validates the state.
func (p *Parser) ParseState(data []byte) (SignedState, error) {
	var s SignedState
	if err := decodeStrict(p.opts.MaxFileSize, data, &s); err != nil {
		return SignedState{}, err
	}
	if err := s.Validate(); err != nil {
		return SignedState{}, err
	}
	if err := validateHMAC(s.HMAC); err != nil {
		return SignedState{}, err
	}
	return s, nil
}

// ParseHeartbeat parses the content of the heartbeat file in strict JSON.
func (p *Parser) ParseHeartbeat(data []byte) (Heartbeat, error) {
	var h Heartbeat
	if err := decodeStrict(p.opts.MaxFileSize, data, &h); err != nil {
		return Heartbeat{}, err
	}
	if h.UpdatedAt.IsZero() || h.UpdatedAt.Unix() <= 0 {
		return Heartbeat{}, fmt.Errorf("%w: updated at %v is not set", ErrInvalid, h.UpdatedAt)
	}
	return h, nil
}
