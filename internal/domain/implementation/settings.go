package implementation

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MaxSettingsSize is the size limit of a `settings` value in bytes: the length of the jsonb
// text form (`octet_length(settings::text)`), which the CHECK of the column uses.
const MaxSettingsSize = 8192

// ErrorDomain is the domain of the errors of this package.
const ErrorDomain errcode.ErrorDomain = "implementation"

func invalid(op errcode.Operation, msg string) *errcode.Error {
	return errcode.NewSystem(ErrorDomain, op, errcode.InvalidInput).WithMsg(msg)
}

// Settings is the `settings` value of an entity row: a JSON object of at most MaxSettingsSize
// bytes. The zero value is `{}`. It reads and writes a jsonb column as it is (it implements
// json.Marshaler and json.Unmarshaler, which pgx uses for jsonb); an implementation reads it
// with DecodeSettings.
type Settings struct {
	raw json.RawMessage
}

// NewSettings checks raw and returns it as Settings: a JSON object (not null, an array or a
// scalar) of at most MaxSettingsSize bytes.
func NewSettings(raw []byte) (Settings, error) {
	compact := bytes.NewBuffer(make([]byte, 0, len(raw)))
	if err := json.Compact(compact, raw); err != nil {
		return Settings{}, invalid(errcode.Update, "settings is not valid JSON")
	}
	if c := compact.Bytes(); len(c) == 0 || c[0] != '{' {
		return Settings{}, invalid(errcode.Update, "settings must be a JSON object")
	}
	if n := jsonbTextSize(compact.Bytes()); n > MaxSettingsSize {
		return Settings{}, invalid(errcode.Update, fmt.Sprintf("settings is %d bytes, over the limit of %d", n, MaxSettingsSize))
	}
	return Settings{raw: compact.Bytes()}, nil
}

// JSON returns the value as JSON. The zero value is `{}`.
func (s Settings) JSON() json.RawMessage {
	if len(s.raw) == 0 {
		return json.RawMessage(`{}`)
	}
	return s.raw
}

// MarshalJSON writes the object.
func (s Settings) MarshalJSON() ([]byte, error) { return s.JSON(), nil }

// UnmarshalJSON checks and reads the object.
func (s *Settings) UnmarshalJSON(b []byte) error {
	v, err := NewSettings(b)
	if err != nil {
		return err
	}
	*s = v
	return nil
}

// DecodeSettings reads s into the struct T of an implementation. An unknown field is an
// error.
func DecodeSettings[T any](s Settings) (T, error) {
	var v T
	dec := json.NewDecoder(bytes.NewReader(s.JSON()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, invalid(errcode.Read, "settings does not match the implementation: "+err.Error())
	}
	return v, nil
}

// EncodeSettings makes the Settings of the struct of an implementation.
func EncodeSettings[T any](v T) (Settings, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return Settings{}, invalid(errcode.Update, "settings cannot be encoded: "+err.Error())
	}
	return NewSettings(raw)
}

// jsonbTextSize is the length of compact JSON in the text form of PostgreSQL jsonb, which
// writes a space after each `:` and `,` outside a string.
func jsonbTextSize(compact []byte) int {
	n := len(compact)
	inString, escaped := false, false
	for _, c := range compact {
		switch {
		case escaped:
			escaped = false
		case inString && c == '\\':
			escaped = true
		case c == '"':
			inString = !inString
		case !inString && (c == ':' || c == ','):
			n++
		}
	}
	return n
}
